package templatekit

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/zxzharmlesszxz/puppet-module-tooling-launcher/v3/internal/scaffold"
)

func generatedTemplate(t *testing.T, provider string) *Template {
	t.Helper()
	files, err := scaffold.Files("team")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for name, body := range files {
		put(t, root, name, string(body))
	}
	host := "git.example.test"
	if provider == "github" {
		host = "github.com"
	}
	template, err := Load(root, host+"/team/template@v1.0.0", fixtureRevision)
	if err != nil {
		t.Fatal(err)
	}
	return template
}

func TestRealGeneratedStarterSyncAuditOverridesAndOwnSuite(t *testing.T) {
	render := rubyRenderer(t)
	for _, provider := range []string{"gitlab", "github"} {
		t.Run(provider, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			t.Cleanup(cancel)
			template := generatedTemplate(t, provider)
			before := snapshot(t, template.Root)
			root := t.TempDir()
			put(t, root, "metadata.json", `{"name":"team-sample","version":"1.0.0"}`)
			put(t, root, ".sync.yml", ".editorconfig:\n  indent_size: 4\n")
			host := "git.example.test"
			if provider == "github" {
				host = "github.com"
			}
			e := &Engine{Root: root, Template: template, Provider: provider, OriginHost: host, Context: ctx, Out: &bytes.Buffer{}, Render: render, Git: func(...string) (string, error) { return "", nil }}
			syncFixture(t, e)
			if !strings.Contains(read(t, root, ".editorconfig"), "indent_size = 4") {
				t.Fatal("ERB defaults/overrides failed")
			}
			plan, err := e.Plan(false)
			if err != nil || len(plan.Errors) != 0 {
				t.Fatalf("generated baseline audit: %+v %v", plan, err)
			}
			for _, target := range []string{".gitlab-ci.yml", GitHubCI} {
				if _, exists := plan.Managed[target]; exists {
					t.Fatalf("starter took ownership of %s", target)
				}
				if _, err := os.Stat(filepath.Join(root, target)); !os.IsNotExist(err) {
					t.Fatalf("starter created a CI file: %s", target)
				}
			}
			put(t, root, ".editorconfig", "drift")
			plan, err = e.Plan(false)
			if err != nil || len(plan.Errors) == 0 {
				t.Fatal("generated baseline accepted drift", err)
			}
			data, err := Fixture(template)
			if err != nil {
				t.Fatal(err)
			}
			body, err := json.Marshal(data)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "fixture.json")
			if err := os.WriteFile(path, body, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(ctx, "ruby", filepath.Join(template.Root, "test/run.rb"))
			cmd.Env = append(cleanEnvironment(), "PMTOOL_TEMPLATE_FIXTURE="+path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("starter's own tests: %s %v", out, err)
			}
			if !reflect.DeepEqual(before, snapshot(t, template.Root)) {
				t.Fatal("template test changed its package")
			}
		})
	}
}
