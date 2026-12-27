package windows

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func newFakeMicrosoftServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/tags", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("org_id") == "" || r.URL.Query().Get("session_id") == "" {
			http.Error(w, "missing session", http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/mdt.js", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `window.dfp={url:"https://ov-df.microsoft.com/?session_id=x&w=ABCDEF0123&rticks='1798387982522'"};`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "ok")
	})
	mux.HandleFunc("/connector/getskuinformationbyproductedition", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ValidationContainer": map[string]any{"Errors": []any{}},
			"Skus": []map[string]any{
				{"Id": "101", "Language": "English", "LocalizedLanguage": "English (United States)"},
				{"Id": "102", "Language": "Arabic", "LocalizedLanguage": "Arabic"},
			},
		})
	})
	mux.HandleFunc("/connector/GetProductDownloadLinksBySku", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") == "" {
			http.Error(w, "missing referer", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ValidationContainer": map[string]any{"Errors": []any{}},
			"ProductDownloadOptions": []map[string]any{
				{"Name": "x86", "DownloadType": 0, "Uri": "https://download.example.test/Win10_22H2_English_x32.iso"},
				{"Name": "x64", "DownloadType": 1, "Uri": "https://download.example.test/Win10_22H2_English_x64.iso?token=abc"},
				{"Name": "arm64", "DownloadType": 2, "Uri": "https://download.example.test/Win10_22H2_English_arm64.iso"},
			},
		})
	})
	return httptest.NewServer(mux)
}

func TestDownloadResolverResolvesX64(t *testing.T) {
	srv := newFakeMicrosoftServer(t)
	defer srv.Close()
	r := &DownloadResolver{
		Client:        srv.Client(),
		ConnectorBase: srv.URL + "/connector",
		TagsBase:      srv.URL,
		OVBase:        srv.URL,
		NewSessionID:  func() string { return "00000000-0000-4000-8000-000000000001" },
		Now:           func() time.Time { return time.Unix(1700000000, 0) },
	}
	res, err := r.Resolve(context.Background(), DownloadProduct{
		Key:        "win10",
		EditionIDs: []int{2618},
		PageURL:    "https://www.microsoft.com/en-us/software-download/windows10",
	}, "en-us", "x64")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.Filename != "Win10_22H2_English_x64.iso" {
		t.Errorf("Filename = %q", res.Filename)
	}
	if !strings.HasPrefix(res.URL, "https://download.example.test/") {
		t.Errorf("URL = %q", res.URL)
	}
	if res.Language != "English (United States)" {
		t.Errorf("Language = %q", res.Language)
	}
}

func TestDownloadResolverLanguageAndErrors(t *testing.T) {
	srv := newFakeMicrosoftServer(t)
	defer srv.Close()
	r := &DownloadResolver{
		Client:        srv.Client(),
		ConnectorBase: srv.URL + "/connector",
		TagsBase:      srv.URL,
		OVBase:        srv.URL,
		NewSessionID:  func() string { return "00000000-0000-4000-8000-000000000001" },
	}
	res, err := r.Resolve(context.Background(), DownloadProduct{
		Key: "win11", EditionIDs: []int{3813}, PageURL: "https://www.microsoft.com/software-download/windows11",
	}, "ar-sa", "arm64")
	if err != nil {
		t.Fatalf("Resolve Arabic arm64: %v", err)
	}
	if res.Filename != "Win10_22H2_English_arm64.iso" || res.Language != "Arabic" {
		t.Errorf("unexpected result: %+v", res)
	}

	if _, err := r.Resolve(context.Background(), DownloadProduct{Key: "win10", EditionIDs: []int{2618}}, "xx-xx", "x64"); err == nil || !strings.Contains(err.Error(), "not available") {
		t.Errorf("unknown language error = %v", err)
	}
	if _, err := r.Resolve(context.Background(), DownloadProduct{Key: "win10", EditionIDs: []int{2618}}, "en-us", "mips"); err == nil {
		t.Error("unsupported arch accepted")
	}
	if _, err := r.Resolve(context.Background(), DownloadProduct{Key: "win10"}, "en-us", "x64"); err == nil {
		t.Error("product without edition IDs accepted")
	}
}

func TestNewSessionID(t *testing.T) {
	id := NewSessionID()
	if len(id) != 36 || strings.Count(id, "-") != 4 {
		t.Fatalf("invalid UUID: %q", id)
	}
	if id == NewSessionID() {
		t.Fatal("session IDs did not change")
	}
}

func TestResolveDownloadLive(t *testing.T) {
	if os.Getenv("KDEPLOY_LIVE_WINDOWS_RESOLVE") != "1" {
		t.Skip("set KDEPLOY_LIVE_WINDOWS_RESOLVE=1 to query Microsoft's live download API")
	}
	r := DefaultDownloadResolver()
	for _, product := range []DownloadProduct{
		{Key: "windows10", EditionIDs: []int{2618}, PageURL: "https://www.microsoft.com/en-us/software-download/windows10"},
		{Key: "windows11", EditionIDs: []int{3813, 3816}, PageURL: "https://www.microsoft.com/en-us/software-download/windows11"},
	} {
		res, err := r.Resolve(context.Background(), product, "en-us", "x64")
		if err != nil {
			t.Fatalf("%s: %v", product.Key, err)
		}
		if !strings.HasPrefix(res.URL, "https://") || !strings.HasSuffix(strings.ToLower(res.Filename), ".iso") {
			t.Errorf("%s returned unexpected result: %+v", product.Key, res)
		}
		t.Logf("%s -> %s (%s)", product.Key, res.Filename, res.Language)
	}
}
