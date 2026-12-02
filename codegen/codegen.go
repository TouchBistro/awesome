//go:build codegen

// Command codegen generates the client wrapper packages under /clients and the
// /internal/compat package that imports all of them.
//
// The service list comes from the `service/` directory of aws-sdk-go-v2 at one
// release tag, read with a blob-less git clone (no GitHub API, no token).
// Output is deterministic: the same tag always produces the same bytes.
//
// Environment:
//
//	SDK_REF   release tag to generate from, e.g. release-2026-11-30.
//	          Empty: the newest `release-*` tag upstream.
//	SDK_REPO  git URL or path of aws-sdk-go-v2. Default: the GitHub repo.
//	OUT_DIR   repository root to write into. Default: `..` (run from /codegen).
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/template"
)

//go:generate go run codegen.go

const (
	defaultSDKRepo = "https://github.com/aws/aws-sdk-go-v2.git"
	releasePrefix  = "release-"
	// sdkReleaseFile records the SDK release tag the clients were generated from,
	// relative to OUT_DIR.
	sdkReleaseFile = "codegen/.sdk-release"
)

// add list of AWS service names to include in the code generation
// if empty, include everything
var include_services = []string{}

// add list of AWS service names to exclude in the code generation
// if empty, exclude nothing
var exclude_services = []string{"internal"}

type config struct {
	repo   string // SDK_REPO
	ref    string // SDK_REF; empty means latest release tag
	outDir string // OUT_DIR
}

func main() {
	cfg := config{
		repo:   envOr("SDK_REPO", defaultSDKRepo),
		ref:    os.Getenv("SDK_REF"),
		outDir: envOr("OUT_DIR", ".."),
	}
	ref, n, err := run(cfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "codegen failed: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("generated %d clients from aws-sdk-go-v2 %s\n", n, ref)
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// run resolves the ref, lists services, renders all files into a staging dir
// and only then replaces the previous output. On error nothing is changed.
func run(cfg config) (ref string, count int, err error) {
	ref = cfg.ref
	if ref == "" {
		if ref, err = latestRelease(cfg.repo); err != nil {
			return "", 0, err
		}
	}
	all, err := listServices(cfg.repo, ref)
	if err != nil {
		return "", 0, err
	}
	services := filterServices(all, include_services, exclude_services)
	if len(services) == 0 {
		return "", 0, fmt.Errorf("no services found under service/ at %s", ref)
	}

	staging, err := os.MkdirTemp(cfg.outDir, ".codegen-*")
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = os.RemoveAll(staging) }()

	for _, svc := range services {
		src, err := render(clientTmpl, clientData{Package: svc, Services: []string{svc}})
		if err != nil {
			return "", 0, fmt.Errorf("render client %s: %w", svc, err)
		}
		if err := writeFile(filepath.Join(staging, "clients", "_"+svc, "client.go"), src); err != nil {
			return "", 0, err
		}
	}
	src, err := render(compatTmpl, services)
	if err != nil {
		return "", 0, fmt.Errorf("render compat: %w", err)
	}
	if err := writeFile(filepath.Join(staging, "internal", "compat", "compat.go"), src); err != nil {
		return "", 0, err
	}
	if err := writeFile(filepath.Join(staging, "sdk-release"), []byte(ref+"\n")); err != nil {
		return "", 0, err
	}

	// swap in the new output
	for _, dir := range []string{"clients", filepath.Join("internal", "compat")} {
		dst := filepath.Join(cfg.outDir, dir)
		if err := os.RemoveAll(dst); err != nil {
			return "", 0, err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return "", 0, err
		}
		if err := os.Rename(filepath.Join(staging, dir), dst); err != nil {
			return "", 0, err
		}
	}
	if err := os.Rename(filepath.Join(staging, "sdk-release"), filepath.Join(cfg.outDir, sdkReleaseFile)); err != nil {
		return "", 0, err
	}
	return ref, len(services), nil
}

// latestRelease returns the newest `release-YYYY-MM-DD*` tag in repo.
func latestRelease(repo string) (string, error) {
	out, err := git("", "ls-remote", "--tags", "--refs", repo, releasePrefix+"*")
	if err != nil {
		return "", err
	}
	var tags []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		if tag := strings.TrimPrefix(fields[1], "refs/tags/"); strings.HasPrefix(tag, releasePrefix) {
			tags = append(tags, tag)
		}
	}
	if len(tags) == 0 {
		return "", fmt.Errorf("no %s* tags found in %s", releasePrefix, repo)
	}
	sort.Strings(tags) // release-YYYY-MM-DD sorts by date
	return tags[len(tags)-1], nil
}

// listServices returns the directory names under service/ at ref. It clones
// without blobs or checkout, so only commit and tree objects are fetched.
func listServices(repo, ref string) ([]string, error) {
	tmp, err := os.MkdirTemp("", "aws-sdk-go-v2-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	if _, err := git("", "clone", "--quiet", "--depth=1", "--filter=blob:none", "--no-checkout",
		"--branch", ref, repo, tmp); err != nil {
		return nil, err
	}
	out, err := git(tmp, "ls-tree", "-d", "--name-only", "HEAD:service")
	if err != nil {
		return nil, err
	}
	var dirs []string
	for _, d := range strings.Split(strings.TrimSpace(out), "\n") {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs, nil
}

func filterServices(all, include, exclude []string) []string {
	in := make(map[string]bool, len(include))
	for _, s := range include {
		in[s] = true
	}
	ex := make(map[string]bool, len(exclude))
	for _, s := range exclude {
		ex[s] = true
	}
	var out []string
	for _, s := range all {
		if (len(in) == 0 || in[s]) && !ex[s] {
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

func render(t *template.Template, data any) ([]byte, error) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, data); err != nil {
		return nil, err
	}
	src, err := format.Source(buf.Bytes())
	if err != nil {
		return nil, fmt.Errorf("gofmt: %w", err)
	}
	return src, nil
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

type clientData struct {
	Package  string
	Services []string
}

var formatPackageName = func(name string) string {
	return fmt.Sprintf("_%v", name)
}

var compatTmpl = template.Must(template.New("compat").Funcs(template.FuncMap{
	"formatPackageName": formatPackageName,
}).Parse(`// AUTO-GENERATED CODE - DO NOT EDIT
// See instructions under /codegen/README.md

//go:build compat

// Package compat imports every generated client so that CI can compile all of
// them against the pinned go.mod:
//
//	go build -tags compat ./internal/compat
//
// It also keeps every service module required in go.mod when running
// go mod tidy. Nothing else may import this package.
package compat

import (
{{- range . }}
	_ "github.com/TouchBistro/awesome/clients/{{ formatPackageName . }}"
{{- end }}
)
`))

var clientTmpl = template.Must(template.New("client").Funcs(template.FuncMap{
	"formatPackageName": formatPackageName,
}).Parse(`
// AUTO-GENERATED CODE - DO NOT EDIT
// See instructions under /codegen/README.md

// Package {{ formatPackageName .Package }} provides AWS client management functions for the {{ .Package }}
// AWS service.
//
// The Client() is a wrapper on {{ .Package }}.NewFromConfig(), which creates & caches
// the client.
//
// The Delete() clears the cached client.
//
package {{ formatPackageName .Package }}

import (
	"sync"

	"github.com/TouchBistro/awesome/providers"
	{{- range .Services}}
	"github.com/aws/aws-sdk-go-v2/service/{{ printf "%v" . }}"
	{{- end}}
)

var cmap sync.Map

{{ range $idx, $svc := .Services}}
// Client builds or returns the singleton {{ $svc }} client for the supplied provider
// If functional options are supplied, they are passed as-is to the underlying NewFromConfig(...)
// for the corresponding client
func Client(provider providers.CredsProvider, optFns ...func(*{{ $svc }}.Options)) (*{{ $svc }}.Client, error) {

	if provider == nil {
		return nil, providers.ErrNilProvider
	}
	if _, ok := cmap.Load(provider.Key()); !ok {
		client := {{ $svc }}.NewFromConfig(provider.Config(), optFns...)
		cmap.Store(provider.Key(),client)
	}
	client, _ := cmap.Load(provider.Key())
	return client.(*{{ $svc }}.Client), nil
}

// Must wraps the _{{ $svc }}.Client( ) function & panics if a non-nil error is returned.
func Must(provider providers.CredsProvider, optFns ...func(*{{ $svc }}.Options)) *{{ $svc }}.Client {

	client, err := Client(provider,optFns...)
	if err != nil {
		panic(err)
	}
	return client
}

// Delete removes the cached {{ $svc }} client for the supplied provider; This foreces the subsequent
// calls to Client() for the same provider to recreate & return a new instnce.
func Delete(provider providers.CredsProvider) error {

	if provider == nil {
		return providers.ErrNilProvider
	}
	if _, ok := cmap.Load(provider.Key()); ok {
		cmap.Delete(provider.Key())
	}
	return nil
}


// Refresh discards the cached {{ $svc }} client if it exists, builds & returns a new singleton instance
func Refresh(provider providers.CredsProvider, optFns ...func(*{{ $svc }}.Options)) (*{{ $svc }}.Client, error) {

	err := Delete(provider)
	if err != nil {
		return nil, err
	}
	return Client(provider,optFns...)
}


{{ end }}
`))
