//go:build codegen

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// fakeSDK creates a local git repo shaped like aws-sdk-go-v2: one commit and
// one release tag per entry in releases, each with the listed service dirs.
func fakeSDK(t *testing.T, releases []struct {
	tag      string
	services []string
}) string {
	t.Helper()
	repo := t.TempDir()
	mustGit(t, repo, "init", "--quiet", "--initial-branch=main")
	for _, r := range releases {
		_ = os.RemoveAll(filepath.Join(repo, "service"))
		for _, s := range r.services {
			p := filepath.Join(repo, "service", s, "go.mod")
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte("module github.com/aws/aws-sdk-go-v2/service/"+s+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		// a plain file under service/ must not become a client
		if err := os.WriteFile(filepath.Join(repo, "service", "README.md"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustGit(t, repo, "add", "-A")
		mustGit(t, repo, "commit", "--quiet", "-m", r.tag)
		mustGit(t, repo, "tag", r.tag)
	}
	return "file://" + repo
}

func mustGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false", "-c", "tag.gpgsign=false"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func outRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "codegen"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

func clientDirs(t *testing.T, root string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, "clients"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		files[strings.TrimPrefix(p, root)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

var twoReleases = []struct {
	tag      string
	services []string
}{
	{"release-2026-01-01", []string{"ec2", "internal", "s3"}},
	{"release-2026-01-02", []string{"ec2", "internal", "s3", "sqs"}},
}

func TestRunLatestRelease(t *testing.T) {
	repo := fakeSDK(t, twoReleases)
	root := outRoot(t)

	ref, n, err := run(config{repo: repo, outDir: root})
	if err != nil {
		t.Fatal(err)
	}
	if ref != "release-2026-01-02" || n != 3 {
		t.Fatalf("got ref=%s n=%d", ref, n)
	}
	if got := strings.Join(clientDirs(t, root), ","); got != "_ec2,_s3,_sqs" {
		t.Fatalf("clients = %s", got)
	}
	release, _ := os.ReadFile(filepath.Join(root, sdkReleaseFile))
	if string(release) != "release-2026-01-02\n" {
		t.Fatalf(".sdk-release = %q", release)
	}

	client, _ := os.ReadFile(filepath.Join(root, "clients", "_sqs", "client.go"))
	for _, want := range []string{"package _sqs", `"github.com/aws/aws-sdk-go-v2/service/sqs"`, "func Refresh("} {
		if !strings.Contains(string(client), want) {
			t.Errorf("client.go missing %q", want)
		}
	}
	if strings.Contains(string(client), "GENERATED ON") {
		t.Error("client.go must not contain a timestamp")
	}

	compat, _ := os.ReadFile(filepath.Join(root, "internal", "compat", "compat.go"))
	if !strings.Contains(string(compat), "//go:build compat") {
		t.Error("compat.go missing build tag")
	}
	for _, s := range []string{"_ec2", "_s3", "_sqs"} {
		if !strings.Contains(string(compat), `_ "github.com/TouchBistro/awesome/clients/`+s+`"`) {
			t.Errorf("compat.go missing import of %s", s)
		}
	}
	if strings.Contains(string(compat), "_internal") {
		t.Error("compat.go imports excluded service")
	}
}

func TestRunIsDeterministic(t *testing.T) {
	repo := fakeSDK(t, twoReleases)
	root := outRoot(t)
	if _, _, err := run(config{repo: repo, outDir: root}); err != nil {
		t.Fatal(err)
	}
	first := snapshot(t, root)
	if _, _, err := run(config{repo: repo, outDir: root}); err != nil {
		t.Fatal(err)
	}
	second := snapshot(t, root)
	if len(first) != len(second) {
		t.Fatalf("file count changed: %d -> %d", len(first), len(second))
	}
	for p, b := range first {
		if second[p] != b {
			t.Errorf("%s changed between identical runs", p)
		}
	}
}

func TestRunPinnedRefRemovesService(t *testing.T) {
	repo := fakeSDK(t, twoReleases)
	root := outRoot(t)
	if _, _, err := run(config{repo: repo, outDir: root}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(config{repo: repo, ref: "release-2026-01-01", outDir: root}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(clientDirs(t, root), ","); got != "_ec2,_s3" {
		t.Fatalf("clients = %s", got)
	}
	compat, _ := os.ReadFile(filepath.Join(root, "internal", "compat", "compat.go"))
	if strings.Contains(string(compat), "_sqs") {
		t.Error("compat.go still imports removed service")
	}
}

func TestRunBadRefLeavesOutputUntouched(t *testing.T) {
	repo := fakeSDK(t, twoReleases)
	root := outRoot(t)
	if _, _, err := run(config{repo: repo, outDir: root}); err != nil {
		t.Fatal(err)
	}
	before := snapshot(t, root)

	if _, _, err := run(config{repo: repo, ref: "release-nope", outDir: root}); err == nil {
		t.Fatal("expected error for unknown ref")
	}
	after := snapshot(t, root)
	if len(before) != len(after) {
		t.Fatalf("output changed after failed run: %d -> %d files", len(before), len(after))
	}
	for p, b := range before {
		if after[p] != b {
			t.Errorf("%s changed after failed run", p)
		}
	}
}

func TestRunNoReleaseTags(t *testing.T) {
	repo := fakeSDK(t, []struct {
		tag      string
		services []string
	}{{"v1.0.0", []string{"s3"}}})
	if _, _, err := run(config{repo: repo, outDir: outRoot(t)}); err == nil {
		t.Fatal("expected error when repo has no release-* tags")
	}
}
