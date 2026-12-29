package cmd

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hazembook/kdeploy/internal/ui"
)

func boolPtr(v bool) *bool { return &v }

func TestImageFilenameFromURL(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://example.com/images/Rocky-10.qcow2", "Rocky-10.qcow2"},
		{"http://example.com/a/b/Ubuntu.img?download=1", "Ubuntu.img"},
		{"https://example.com/images/with%20space.qcow2", "with space.qcow2"},
	}
	for _, tt := range tests {
		got, err := imageFilenameFromURL(tt.url)
		if err != nil {
			t.Errorf("imageFilenameFromURL(%q): %v", tt.url, err)
			continue
		}
		if got != tt.want {
			t.Errorf("imageFilenameFromURL(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}

	for _, rawURL := range []string{
		"",
		"ftp://example.com/image.qcow2",
		"https://example.com/",
		"https://example.com",
		"https://example.com/images/%2e%2e%2Fevil.qcow2",
		"https://example.com/images/..",
		"not a url",
	} {
		if _, err := imageFilenameFromURL(rawURL); err == nil {
			t.Errorf("imageFilenameFromURL(%q) accepted", rawURL)
		}
	}
}

func TestResolveDownloadArg(t *testing.T) {
	catalog := buildCatalog()
	url, err := resolveDownloadArg(catalog, catalog[0].Key)
	if err != nil {
		t.Fatalf("resolve known key: %v", err)
	}
	if url != catalog[0].URL {
		t.Fatalf("known key URL = %q, want %q", url, catalog[0].URL)
	}

	custom := "https://example.com/custom.qcow2"
	url, err = resolveDownloadArg(catalog, custom)
	if err != nil || url != custom {
		t.Fatalf("resolve URL = %q, %v", url, err)
	}

	if _, err := resolveDownloadArg(catalog, "missing"); err == nil {
		t.Fatal("unknown key accepted")
	}
}

func TestConfirmDownloadOverwrite(t *testing.T) {
	oldSkip := skipConfirm
	defer func() { skipConfirm = oldSkip }()

	dir := t.TempDir()
	dest := filepath.Join(dir, "image.qcow2")
	if err := os.WriteFile(dest, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	u := ui.NewWithOptions(ui.Options{
		Out:         os.Stdout,
		Err:         os.Stderr,
		Interactive: boolPtr(false),
		Env:         []string{"TERM=dumb"},
	})

	skipConfirm = true
	confirmed, err := confirmDownloadOverwrite(context.Background(), u, dest, "image.qcow2")
	if err != nil || !confirmed {
		t.Fatalf("--yes overwrite = %v, %v", confirmed, err)
	}

	skipConfirm = false
	if _, err := confirmDownloadOverwrite(context.Background(), u, dest, "image.qcow2"); !errors.Is(err, ui.ErrNonInteractive) {
		t.Fatalf("non-interactive overwrite error = %v, want ErrNonInteractive", err)
	}

	missing := filepath.Join(dir, "missing.qcow2")
	confirmed, err = confirmDownloadOverwrite(context.Background(), u, missing, "missing.qcow2")
	if err != nil || confirmed {
		t.Fatalf("missing destination = %v, %v", confirmed, err)
	}
}

func TestBuildCatalog(t *testing.T) {
	entries := buildCatalog()
	if len(entries) == 0 {
		t.Fatal("empty catalog")
	}
	seen := make(map[string]bool)
	for _, entry := range entries {
		if entry.Key == "" || entry.Name == "" || (entry.URL == "" && entry.Windows == nil) {
			t.Errorf("incomplete entry: %+v", entry)
		}
		if seen[entry.Key] {
			t.Errorf("duplicate catalog key %q", entry.Key)
		}
		seen[entry.Key] = true
	}
	for _, want := range []string{"windows10", "windows11", "windows11-eval"} {
		if !seen[want] {
			t.Errorf("catalog missing %q", want)
		}
	}
}

func TestWindowsCatalogSelection(t *testing.T) {
	catalog := buildCatalog()
	selection, err := selectionFromArg(catalog, "windows10")
	if err != nil {
		t.Fatal(err)
	}
	if selection.Windows == nil || selection.Windows.Key != "windows10" {
		t.Fatalf("selection = %+v", selection)
	}
	if _, err := resolveDownloadArg(catalog, "windows10"); err == nil {
		t.Error("resolveDownloadArg accepted dynamic Windows product")
	}
	eval, err := selectionFromArg(catalog, "windows11-eval")
	if err != nil || !eval.FollowRedirect || eval.URL == "" {
		t.Fatalf("windows11-eval selection = %+v, %v", eval, err)
	}
	custom, err := selectionFromArg(catalog, "https://example.com/custom.iso")
	if err != nil || custom.URL != "https://example.com/custom.iso" {
		t.Fatalf("custom selection = %+v, %v", custom, err)
	}
}

func TestResolveEvalRedirectLive(t *testing.T) {
	if os.Getenv("KDEPLOY_LIVE_WINDOWS_RESOLVE") != "1" {
		t.Skip("set KDEPLOY_LIVE_WINDOWS_RESOLVE=1 to resolve the live Microsoft fwlink")
	}
	entry, ok := lookupDownloadEntry(buildCatalog(), "windows11-eval")
	if !ok {
		t.Fatal("catalog missing windows11-eval")
	}
	rawURL, err := resolveDownloadSelection(context.Background(), selectionFromEntry(entry), "en-us", "x64")
	if err != nil {
		t.Fatalf("resolve windows11-eval: %v", err)
	}
	filename, err := imageFilenameFromURL(rawURL)
	if err != nil {
		t.Fatalf("resolved URL has no filename (%s): %v", rawURL, err)
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".iso") {
		t.Errorf("resolved eval filename = %q", filename)
	}
	t.Logf("windows11-eval -> %s", filename)
}

func TestResolveRedirectURL(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fwlink":
			http.Redirect(w, r, srv.URL+"/Win11_Eval.iso", http.StatusFound)
		case "/Win11_Eval.iso":
			w.Header().Set("Content-Length", "2")
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte("ok"))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	final, err := resolveRedirectURL(context.Background(), srv.URL+"/fwlink")
	if err != nil {
		t.Fatalf("resolveRedirectURL: %v", err)
	}
	if !strings.HasSuffix(final, "/Win11_Eval.iso") {
		t.Errorf("final URL = %q", final)
	}
}

func TestDownloadFileWithOptionsAria2c(t *testing.T) {
	if !commandExists("aria2c") {
		t.Skip("aria2c not installed")
	}
	t.Setenv("http_proxy", "")
	t.Setenv("HTTP_PROXY", "")
	t.Setenv("https_proxy", "")
	t.Setenv("HTTPS_PROXY", "")
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	payload := "test-image-content"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := downloadFileWithOptions(srv.URL+"/sample.iso", dir, false); err != nil {
		t.Fatalf("downloadFileWithOptions: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "sample.iso"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != payload {
		t.Fatalf("downloaded %q, want %q", got, payload)
	}
}
