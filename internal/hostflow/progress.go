package hostflow

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

const waitHeartbeat = time.Minute

type waitDisplay struct {
	message             string
	started, lastReport time.Time
	frame               int
	visible             bool
	rows                int
	panel               []string
	panelStatus         string
	finished            bool
}

func (e *Engine) pause(message string, delay time.Duration) (err error) {
	if err := e.Context.Err(); err != nil {
		return err
	}
	e.outputMu.Lock()
	now := time.Now()
	if e.wait.started.IsZero() {
		e.wait.started = now
	}
	message = cleanProgressText(message)
	changed := e.wait.message != message
	e.wait.message = message
	e.renderWait(now, changed)
	err = e.outputErr
	e.outputMu.Unlock()
	if err != nil {
		return err
	}

	ctx, cancel := context.WithCancel(e.Context)
	defer cancel()
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		interval := time.Second
		if e.Interactive {
			interval = 100 * time.Millisecond
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				e.outputMu.Lock()
				e.renderWait(now, false)
				failed := e.outputErr != nil
				e.outputMu.Unlock()
				if failed {
					cancel()
					return
				}
			}
		}
	}()
	defer func() {
		close(done)
		<-stopped
		if e.outputErr != nil {
			err = e.outputErr
		}
	}()
	return e.Sleep(ctx, delay)
}

// renderWait is called with outputMu held. Display ticks never poll the API.
func (e *Engine) renderWait(now time.Time, changed bool) {
	elapsed := int(now.Sub(e.wait.started).Seconds())
	duration := fmt.Sprintf("%02d:%02d", elapsed/60, elapsed%60)
	if !e.Interactive {
		if changed || e.wait.lastReport.IsZero() || now.Sub(e.wait.lastReport) >= waitHeartbeat {
			e.write("[WAIT] %s; elapsed %s\n", e.wait.message, duration)
			e.wait.lastReport = now
		}
		return
	}

	frames := []rune("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
	marker := frames[e.wait.frame%len(frames)]
	if e.wait.panelStatus == "success" {
		marker = '✓'
	} else if e.wait.panelStatus != "" && !active(e.wait.panelStatus) {
		marker = '!'
	} else if e.wait.finished {
		marker = '•'
	}
	width, height := e.Columns, e.Rows
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}
	panel := e.wait.panel
	if len(panel) == 0 {
		panel = []string{e.wait.message}
	}
	suffix := " | elapsed " + duration
	message := truncateProgress(panel[0], max(width-len(suffix)-4, 0))
	lines := []string{fmt.Sprintf("%c %s%s", marker, message, suffix)}
	lines = append(lines, panel[1:]...)
	limit := max(height-2, 1)
	if len(lines) > limit {
		hidden := len(lines) - limit + 1
		lines = lines[:limit]
		if limit > 1 {
			lines[limit-1] = fmt.Sprintf("  ... %d more jobs", hidden)
		}
	}
	for i, line := range lines {
		lines[i] = truncateProgress(line, max(width-1, 0))
	}
	e.clearWaitDisplay()
	e.write("\r\x1b[2K%s", strings.Join(lines, "\r\n"))
	e.wait.visible = true
	e.wait.rows = len(lines)
	e.wait.frame++
}

func cleanProgressText(text string) string {
	text = logEscapes.ReplaceAllString(text, "")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
}

func (e *Engine) updatePipelinePanel(p Pipeline, jobs []Job) {
	e.outputMu.Lock()
	defer e.outputMu.Unlock()
	if e.wait.started.IsZero() {
		e.wait.started = time.Now()
	}
	sorted := append([]Job(nil), jobs...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ID == sorted[j].ID {
			return sorted[i].Name < sorted[j].Name
		}
		return sorted[i].ID < sorted[j].ID
	})
	e.wait.panel = []string{cleanProgressText(fmt.Sprintf("pipeline %d %s | %s %s", p.ID, p.Status, e.Project.Name, p.URL))}
	for _, job := range sorted {
		e.wait.panel = append(e.wait.panel, cleanProgressText(fmt.Sprintf("  job %d %-10s %s %s", job.ID, job.Status, job.Name, job.URL)))
	}
	e.wait.panelStatus = p.Status
	e.renderWait(time.Now(), true)
}

// Reserve two cells per non-ASCII rune to avoid wrapping wide Unicode text.
func truncateProgress(text string, width int) string {
	cells := 0
	for _, r := range text {
		cells++
		if r > unicode.MaxASCII {
			cells++
		}
	}
	if cells <= width {
		return text
	}
	if width < 3 {
		return strings.Repeat(".", width)
	}
	var result strings.Builder
	for _, r := range text {
		cost := 1
		if r > unicode.MaxASCII {
			cost = 2
		}
		if width-cost < 3 {
			break
		}
		result.WriteRune(r)
		width -= cost
	}
	return result.String() + "..."
}

func (e *Engine) clearWaitDisplay() {
	if !e.wait.visible {
		return
	}
	rows := max(e.wait.rows, 1)
	up := ""
	if rows > 1 {
		up = fmt.Sprintf("\x1b[%dA", rows-1)
	}
	e.write("\r%s\x1b[2K%s%s", up, strings.Repeat("\r\n\x1b[2K", rows-1), up)
	e.wait.visible = false
	e.wait.rows = 0
}

func (e *Engine) finishWait() {
	e.outputMu.Lock()
	defer e.outputMu.Unlock()
	if len(e.wait.panel) > 0 {
		e.wait.finished = true
		e.renderWait(time.Now(), false)
		e.write("\r\n")
	} else {
		e.clearWaitDisplay()
	}
	e.wait = waitDisplay{}
}
