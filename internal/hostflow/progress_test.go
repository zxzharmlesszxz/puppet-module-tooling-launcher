package hostflow

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
	"unicode"
)

func progressEngine(t *testing.T, out io.Writer) *Engine {
	t.Helper()
	return &Engine{Context: t.Context(), Out: out, Sleep: func(ctx context.Context, delay time.Duration) error {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}}
}

func TestWaitLogsChangesAndHeartbeatAcrossPolls(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		out := &bytes.Buffer{}
		e := progressEngine(t, out)
		for range 13 {
			if err := e.pause("pipeline 17 running", 5*time.Second); err != nil {
				t.Fatal(err)
			}
		}
		if err := e.pause("required approval", time.Second); err != nil {
			t.Fatal(err)
		}
		body := out.String()
		if strings.Count(body, "pipeline 17 running") != 2 || strings.Count(body, "required approval") != 1 ||
			!strings.Contains(body, "elapsed 01:00") || !strings.Contains(body, "elapsed 01:05") ||
			strings.ContainsAny(body, "\r\x1b") {
			t.Fatalf("polls were repeated or heartbeat/state changes were lost: %q", body)
		}
	})
}

func TestWaitHeartbeatDuringLongPollDelay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		out := &bytes.Buffer{}
		e := progressEngine(t, out)
		if err := e.pause("required approval", 131*time.Second); err != nil {
			t.Fatal(err)
		}
		if strings.Count(out.String(), "[WAIT]") != 3 || !strings.Contains(out.String(), "elapsed 02:00") {
			t.Fatalf("long sleep lost its heartbeat: %q", out)
		}
	})
}

func TestTerminalWaitAnimatesOneLineAndPreservesNotices(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		out := &bytes.Buffer{}
		e := progressEngine(t, out)
		e.Interactive, e.Columns = true, 60
		if err := e.pause("pipeline 17 running", 1200*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		animation := out.String()
		if strings.Contains(animation, "\n") || !strings.Contains(animation, "⠋") ||
			!strings.Contains(animation, "⠙") || !strings.Contains(animation, "elapsed 00:01") {
			t.Fatalf("wait did not animate in place: %q", animation)
		}
		e.print("[WARN] saved diagnostic\n")
		e.finishWait()
		if !strings.HasSuffix(out.String(), "\r\x1b[2K[WARN] saved diagnostic\n") {
			t.Fatalf("notice was joined to or erased by progress: %q", out)
		}
	})
}

func TestWaitTruncatesAndSanitizesTerminalMessages(t *testing.T) {
	for _, width := range []int{1, 12, 40, 80} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			out := &bytes.Buffer{}
			e := progressEngine(t, out)
			e.Interactive, e.Columns = true, width
			e.Sleep = func(context.Context, time.Duration) error { return nil }
			message := "\x1b[31m" + strings.Repeat("專案", 50) + "\n\r\t"
			if err := e.pause(message, time.Second); err != nil {
				t.Fatal(err)
			}
			line := strings.TrimPrefix(out.String(), "\r\x1b[2K")
			cells := 0
			for _, r := range line {
				if unicode.IsControl(r) {
					t.Fatalf("control character in status: %q", line)
				}
				cells++
				if r > unicode.MaxASCII {
					cells++
				}
			}
			if cells >= width || width >= 40 && !strings.Contains(line, "elapsed 00:00") {
				t.Fatalf("progress wrapped or lost elapsed time: width=%d, %q", width, line)
			}
			e.finishWait()
		})
	}
}

func TestWaitCancellationStopsRenderer(t *testing.T) {
	for _, interactive := range []bool{false, true} {
		t.Run(map[bool]string{false: "log", true: "terminal"}[interactive], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				out := &bytes.Buffer{}
				e := progressEngine(t, out)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				e.Context, e.Interactive = ctx, interactive
				time.AfterFunc(250*time.Millisecond, cancel)
				if err := e.pause("pipeline 17 running", time.Minute); !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
				e.finishWait()
				body := out.String()
				time.Sleep(2 * time.Second)
				if out.String() != body || e.wait.visible {
					t.Fatal("renderer survived cancellation")
				}
			})
		})
	}
}

type failingProgressWriter struct {
	writes int
}

func (w *failingProgressWriter) Write(body []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return 0, io.ErrClosedPipe
	}
	return len(body), nil
}

func TestWaitOutputFailureCancelsSleep(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		writer := &failingProgressWriter{}
		e := progressEngine(t, writer)
		e.Interactive = true
		started := time.Now()
		if err := e.pause("pipeline 17 running", time.Hour); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatal(err)
		}
		if time.Since(started) >= time.Second {
			t.Fatal("output failure did not cancel the sleep promptly")
		}
	})
}

func TestRunClearsWaitOnSuccessFailureAndCancellation(t *testing.T) {
	for _, outcome := range []string{"success", "failed", "canceled", "api-error"} {
		t.Run(outcome, func(t *testing.T) {
			e, api, out, _ := fixture(t)
			e.Interactive = true
			api.branch = func(string) (Branch, error) { return Branch{SHA: "abc"}, nil }
			api.pipelines = func(q PipelineQuery) ([]Pipeline, error) {
				return []Pipeline{{ID: 17, Ref: q.Ref, SHA: "abc", Status: "running"}}, nil
			}
			api.pipeline = func(id int64) (Pipeline, error) {
				if outcome == "api-error" {
					return Pipeline{}, io.ErrUnexpectedEOF
				}
				return Pipeline{ID: id, Ref: "main", SHA: "abc", Status: outcome}, nil
			}
			if outcome == "canceled" {
				e.Sleep = func(context.Context, time.Duration) error { return context.Canceled }
			}
			err := e.Run(Options{Command: "pipeline-jobs", Ref: "main", Watch: time.Second})
			if (err == nil) != (outcome == "success") || e.wait.visible || !e.wait.started.IsZero() {
				t.Fatalf("outcome=%s err=%v wait=%+v", outcome, err, e.wait)
			}
			e.print("[RESULT] %s\n", outcome)
			if !strings.HasSuffix(out.String(), "[RESULT] "+outcome+"\n") {
				t.Fatal(out)
			}
		})
	}
}

func TestPipelineWatchUpdatesTerminalAndLogsChanges(t *testing.T) {
	for _, mode := range []string{"terminal", "log"} {
		t.Run(mode, func(t *testing.T) {
			e, api, out, _ := fixture(t)
			e.Interactive = mode == "terminal"
			poll := 0
			api.branch = func(string) (Branch, error) { return Branch{SHA: "abc"}, nil }
			api.pipelines = func(q PipelineQuery) ([]Pipeline, error) {
				return []Pipeline{{ID: 17, Ref: q.Ref, SHA: "abc", Status: "running"}}, nil
			}
			api.pipeline = func(id int64) (Pipeline, error) {
				poll++
				status := "running"
				if poll == 3 {
					status = "success"
				}
				return Pipeline{ID: id, Ref: "main", SHA: "abc", Status: status}, nil
			}
			api.jobs = func(int64) ([]Job, error) {
				jobs := []Job{{ID: 1, Name: "validate", Status: "running"}, {ID: 2, Name: "unit", Status: "pending"}}
				if poll == 1 {
					return []Job{jobs[1], jobs[0]}, nil
				}
				if poll >= 2 {
					jobs[0].Status, jobs[1].Status = "success", "running"
					jobs = append(jobs, Job{ID: 3, Name: "publish", Status: "pending"})
				}
				if poll == 3 {
					jobs[1].Status, jobs[2].Status = "success", "success"
				}
				return jobs, nil
			}
			if err := e.Run(Options{Command: "pipeline-jobs", Ref: "main", Watch: time.Second}); err != nil {
				t.Fatal(err)
			}
			if e.Interactive {
				e.print("[RESULT] done\n")
				screen := terminalSnapshot(t, out.String())
				if len(screen) != 5 || !strings.Contains(screen[0], "pipeline 17 success") ||
					strings.Contains(strings.Join(screen, "\n"), "running") {
					t.Fatalf("terminal retained obsolete states or duplicated rows: %q", screen)
				}
				for i, name := range []string{"validate", "unit", "publish"} {
					line := strings.Join(strings.Fields(screen[i+1]), " ")
					if !strings.Contains(line, "success "+name) {
						t.Fatalf("job order or final status changed: %q", screen)
					}
				}
				if poll != 3 || screen[4] != "[RESULT] done" {
					t.Fatalf("polling or final output changed: polls=%d, %q", poll, screen)
				}
				return
			}
			for _, text := range []string{"pipeline 17 running ", "job 1 validate running", "job 1 validate success",
				"job 2 unit pending", "job 2 unit running", "job 2 unit success", "job 3 publish pending", "job 3 publish success"} {
				if strings.Count(out.String(), text) != 1 {
					t.Fatalf("missing or repeated state %q in %q", text, out)
				}
			}
			if poll != 3 || strings.Count(out.String(), "[WAIT]") != 1 || strings.ContainsAny(out.String(), "\r\x1b") {
				t.Fatalf("polling or log suppression changed: polls=%d, %q", poll, out)
			}
		})
	}
}

func TestWaitKeepsConcurrentDiagnosticOutput(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		out := &bytes.Buffer{}
		e := progressEngine(t, out)
		e.Interactive = true
		time.AfterFunc(250*time.Millisecond, func() {
			e.print("[WARN] diagnostic during wait\n")
		})
		if err := e.pause("pipeline 17 running", time.Second); err != nil {
			t.Fatal(err)
		}
		e.finishWait()
		if strings.Count(out.String(), "[WARN] diagnostic during wait\n") != 1 ||
			!strings.Contains(out.String(), "\r\x1b[2K[WARN]") {
			t.Fatalf("diagnostic output was lost or joined to the status: %q", out)
		}
	})
}

func terminalSnapshot(t *testing.T, output string) []string {
	t.Helper()
	lines := [][]rune{nil}
	row, column := 0, 0
	runes := []rune(output)
	for i := 0; i < len(runes); i++ {
		switch runes[i] {
		case '\r':
			column = 0
		case '\n':
			row++
			column = 0
			if row == len(lines) {
				lines = append(lines, nil)
			}
		case '\x1b':
			if i+2 >= len(runes) || runes[i+1] != '[' {
				t.Fatal("unsupported terminal escape")
			}
			end := i + 2
			for end < len(runes) && runes[end] >= '0' && runes[end] <= '9' {
				end++
			}
			if end == len(runes) {
				t.Fatal("unfinished terminal escape")
			}
			argument := string(runes[i+2 : end])
			switch runes[end] {
			case 'A':
				count, err := strconv.Atoi(argument)
				if err != nil || count > row {
					t.Fatal("renderer moved above its display", argument, row)
				}
				row -= count
			case 'K':
				if argument != "2" {
					t.Fatal("unexpected erase operation", argument)
				}
				lines[row] = nil
			default:
				t.Fatal("unsupported terminal operation", string(runes[end]))
			}
			i = end
		default:
			for len(lines[row]) <= column {
				lines[row] = append(lines[row], ' ')
			}
			lines[row][column] = runes[i]
			column++
		}
	}
	var result []string
	for _, line := range lines {
		result = append(result, strings.TrimRight(string(line), " "))
	}
	for len(result) > 0 && result[len(result)-1] == "" {
		result = result[:len(result)-1]
	}
	return result
}

func TestTerminalPanelRemovesStaleRowsAndKeepsDiagnostics(t *testing.T) {
	out := &bytes.Buffer{}
	e := progressEngine(t, out)
	e.Interactive, e.Columns = true, 100
	pipeline := Pipeline{ID: 17, Status: "running"}
	e.updatePipelinePanel(pipeline, []Job{{ID: 2, Name: "unit", Status: "pending"}, {ID: 1, Name: "validate", Status: "running"}})
	e.print("[WARN] diagnostic\n")
	e.updatePipelinePanel(pipeline, []Job{{ID: 3, Name: "publish", Status: "pending"}, {ID: 1, Name: "validate", Status: "success"}, {ID: 2, Name: "unit", Status: "running"}})
	pipeline.Status = "success"
	e.updatePipelinePanel(pipeline, []Job{{ID: 1, Name: "validate", Status: "success"}})
	e.finishWait()
	e.print("[OK] complete\n")
	screen := terminalSnapshot(t, out.String())
	if len(screen) != 4 || screen[0] != "[WARN] diagnostic" || screen[3] != "[OK] complete" ||
		!strings.Contains(screen[1], "pipeline 17 success") ||
		!strings.Contains(screen[2], "validate") ||
		strings.Contains(strings.Join(screen, "\n"), "publish") {
		t.Fatalf("panel left stale rows or erased diagnostics: %q", screen)
	}
}

func TestTerminalPanelFitsHeightAndStripsInjectedControlCodes(t *testing.T) {
	out := &bytes.Buffer{}
	e := progressEngine(t, out)
	e.Interactive, e.Rows, e.Columns = true, 6, 60
	jobs := make([]Job, 10)
	for i := range jobs {
		jobs[i] = Job{ID: int64(i + 1), Name: "\x1b[31m" + strings.Repeat("專案", 20) + "\n", Status: "running"}
	}
	e.updatePipelinePanel(Pipeline{ID: 17, Status: "running"}, jobs)
	e.finishWait()
	e.print("[OK] complete\n")
	screen := terminalSnapshot(t, out.String())
	if len(screen) != 5 || !strings.Contains(screen[0], "pipeline 17 running") ||
		screen[3] != "  ... 8 more jobs" || screen[4] != "[OK] complete" {
		t.Fatalf("panel exceeded the viewport or lost its summary: %q", screen)
	}
	for _, line := range screen {
		if len([]rune(line)) >= 60 || strings.Contains(line, "⠋") {
			t.Fatalf("final panel wrapped or retained an active spinner: %q", screen)
		}
	}
}
