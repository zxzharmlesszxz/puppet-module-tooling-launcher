package scaffold

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const starterName = "team_template"

func TestStarterDocumentsOptInCI(t *testing.T) {
	files, err := Files(starterName)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"moduleroot/.editorconfig.erb", "test/run.rb", "docs/SCHEMA.md"} {
		if len(files[path]) == 0 {
			t.Fatalf("starter asset missing: %s", path)
		}
	}
	var manifest map[string]any
	if err := yaml.Unmarshal(files["template.yml"], &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest["schema"] != 1 || manifest["name"] != starterName {
		t.Fatal("invalid manifest", manifest)
	}
	if _, exists := manifest["ci"]; exists {
		t.Fatal("starter enables CI synchronization")
	}
	body := string(files["template.yml"])
	for _, fragment := range []string{"# ci:", "#   gitlab: ci/puppet-module.yml", "#   github: .github/workflows/puppet-module.yml", "README.md#synchronize-your-ci-to-modules"} {
		if !strings.Contains(body, fragment) {
			t.Fatalf("missing CI example or README link: %s", fragment)
		}
	}
	if !strings.Contains(string(files["README.md"]), "## Synchronize your CI to modules") {
		t.Fatal("manifest refers to a missing README section")
	}
	for path, content := range files {
		if strings.Contains(string(content), "PMTOOL_TEMPLATE_NAME") || strings.Contains(string(content), "syneforge") || strings.Contains(string(content), "/Users/") {
			t.Fatalf("nonneutral starter: %s", path)
		}
		if path == "VERSION" || path == ".gitlab-ci.yml" || strings.HasPrefix(path, "ci/") || strings.HasPrefix(path, ".github/workflows/") {
			t.Fatalf("unexpected generated file: %s", path)
		}
	}
}

func TestGenerationNeverOverwritesOrTraverses(t *testing.T) {
	base := t.TempDir()
	physical, err := filepath.EvalSymlinks(base)
	if err != nil {
		t.Fatal(err)
	}
	destination := filepath.Join(physical, "template")
	files, err := Files(starterName)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(destination, files); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(destination, "template.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(destination, files); err == nil {
		t.Fatal("existing output accepted")
	}
	after, err := os.ReadFile(filepath.Join(destination, "template.yml"))
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatal("existing output changed")
	}
	link := filepath.Join(physical, "link")
	if err := os.Symlink(destination, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Generate(link, files); err == nil {
		t.Fatal("output symlink followed")
	}
	if _, err := Generate(filepath.Join(link, "child"), files); err == nil {
		t.Fatal("parent symlink followed")
	}
	for _, path := range []string{"../escape", "/absolute", "a/../b", ".git/config", "a\\b"} {
		output := filepath.Join(physical, "unsafe")
		if _, err := Generate(output, map[string][]byte{path: []byte("fixture")}); err == nil {
			t.Fatalf("unsafe path %s", path)
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatal("validation wrote output")
		}
	}
}

func TestStarterRejectsInvalidNames(t *testing.T) {
	for _, name := range []string{"", "../bad", "Upper", "1team"} {
		if _, err := Files(name); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
}
