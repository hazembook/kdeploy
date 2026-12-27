package windows

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

// DownloadProduct describes a Microsoft consumer Windows ISO product whose
// temporary download URL must be resolved through Microsoft's connector API.
type DownloadProduct struct {
	Key        string
	Name       string
	EditionIDs []int
	PageURL    string
}

// DownloadResult is a resolved, time-limited ISO download URL.
type DownloadResult struct {
	URL      string
	Filename string
	Language string
}

// DownloadResolver resolves official Microsoft Windows ISO download links.
// Endpoints and helpers are fields so tests can use a local HTTP server.
type DownloadResolver struct {
	Client        *http.Client
	ConnectorBase string
	TagsBase      string
	OVBase        string
	ProfileID     string
	OrgID         string
	InstanceID    string
	NewSessionID  func() string
	Now           func() time.Time
}

// DefaultDownloadResolver returns the production Microsoft endpoints.
func DefaultDownloadResolver() *DownloadResolver {
	return &DownloadResolver{
		Client:        &http.Client{Timeout: 30 * time.Second},
		ConnectorBase: "https://www.microsoft.com/software-download-connector/api",
		TagsBase:      "https://vlscppe.microsoft.com",
		OVBase:        "https://ov-df.microsoft.com",
		ProfileID:     "606624d44113",
		OrgID:         "y6jn8c31",
		InstanceID:    "560dc9f3-1aa5-4a2f-b63c-9e18f8d0e175",
		NewSessionID:  NewSessionID,
		Now:           time.Now,
	}
}

// NewSessionID creates a random UUID-style session identifier.
func NewSessionID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is extremely rare; fall back to a time value.
		return fmt.Sprintf("%08x-0000-4000-8000-000000000000", time.Now().UnixNano())
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type apiError struct {
	Type    int    `json:"Type"`
	Value   string `json:"Value"`
	Message string `json:"Message"`
}

type validationContainer struct {
	Errors    []apiError `json:"Errors"`
	ErrorList []apiError `json:"ErrorList"`
}

type skuEntry struct {
	ID                string `json:"Id"`
	Language          string `json:"Language"`
	LocalizedLanguage string `json:"LocalizedLanguage"`
}

type skuResponse struct {
	Errors              []apiError          `json:"Errors"`
	ValidationContainer validationContainer `json:"ValidationContainer"`
	Skus                []skuEntry          `json:"Skus"`
}

type downloadOption struct {
	Name         string `json:"Name"`
	URI          string `json:"Uri"`
	DownloadType int    `json:"DownloadType"`
}

type linksResponse struct {
	Errors                 []apiError          `json:"Errors"`
	ValidationContainer    validationContainer `json:"ValidationContainer"`
	ProductDownloadOptions []downloadOption    `json:"ProductDownloadOptions"`
}

type skuSession struct {
	sessionID string
	sku       skuEntry
}

// Resolve asks Microsoft for a fresh signed ISO URL for product. locale is a
// language code such as en-us or a Microsoft language name; arch defaults to
// x64 and accepts x64, x86, or arm64.
func (r *DownloadResolver) Resolve(ctx context.Context, product DownloadProduct, locale, arch string) (DownloadResult, error) {
	if r == nil {
		r = DefaultDownloadResolver()
	}
	if r.Client == nil {
		r.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if r.NewSessionID == nil {
		r.NewSessionID = NewSessionID
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if r.ConnectorBase == "" {
		r.ConnectorBase = "https://www.microsoft.com/software-download-connector/api"
	}
	if r.TagsBase == "" {
		r.TagsBase = "https://vlscppe.microsoft.com"
	}
	if r.OVBase == "" {
		r.OVBase = "https://ov-df.microsoft.com"
	}
	if r.ProfileID == "" {
		r.ProfileID = "606624d44113"
	}
	if r.OrgID == "" {
		r.OrgID = "y6jn8c31"
	}
	if r.InstanceID == "" {
		r.InstanceID = "560dc9f3-1aa5-4a2f-b63c-9e18f8d0e175"
	}
	if len(product.EditionIDs) == 0 {
		return DownloadResult{}, fmt.Errorf("Windows product %q has no edition IDs", product.Key)
	}
	locale = strings.TrimSpace(locale)
	if locale == "" {
		locale = "en-us"
	}

	var entries []skuSession
	for _, editionID := range product.EditionIDs {
		sessionID := r.NewSessionID()
		if err := r.primeSession(ctx, sessionID); err != nil {
			return DownloadResult{}, err
		}
		q := url.Values{}
		q.Set("profile", r.ProfileID)
		q.Set("productEditionId", fmt.Sprintf("%d", editionID))
		q.Set("SKU", "undefined")
		q.Set("friendlyFileName", "undefined")
		q.Set("Locale", locale)
		q.Set("sessionID", sessionID)
		body, err := r.get(ctx, r.ConnectorBase+"/getskuinformationbyproductedition?"+q.Encode(), nil)
		if err != nil {
			return DownloadResult{}, fmt.Errorf("query Windows editions: %w", err)
		}
		var resp skuResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return DownloadResult{}, fmt.Errorf("decode Windows edition response: %w", err)
		}
		if apiErr := firstAPIError(resp.Errors, resp.ValidationContainer); apiErr != "" {
			return DownloadResult{}, fmt.Errorf("Microsoft download API: %s", apiErr)
		}
		if len(resp.Skus) == 0 {
			return DownloadResult{}, fmt.Errorf("Microsoft returned no editions for %s (edition %d)", locale, editionID)
		}
		for _, sku := range resp.Skus {
			entries = append(entries, skuSession{sessionID: sessionID, sku: sku})
		}
	}

	selected, languageName, err := selectLanguage(entries, locale)
	if err != nil {
		return DownloadResult{}, err
	}
	archType, err := downloadTypeForArch(arch)
	if err != nil {
		return DownloadResult{}, err
	}
	referer := product.PageURL
	if referer == "" {
		referer = "https://www.microsoft.com/en-us/software-download/windows11"
	}
	var options []downloadOption
	for _, entry := range selected {
		q := url.Values{}
		q.Set("profile", r.ProfileID)
		q.Set("productEditionId", "undefined")
		q.Set("SKU", entry.sku.ID)
		q.Set("friendlyFileName", "undefined")
		q.Set("Locale", locale)
		q.Set("sessionID", entry.sessionID)
		body, err := r.get(ctx, r.ConnectorBase+"/GetProductDownloadLinksBySku?"+q.Encode(), map[string]string{"Referer": referer})
		if err != nil {
			return DownloadResult{}, fmt.Errorf("resolve Windows download URL: %w", err)
		}
		var resp linksResponse
		if err := json.Unmarshal(body, &resp); err != nil {
			return DownloadResult{}, fmt.Errorf("decode Windows download response: %w", err)
		}
		if apiErr := firstAPIError(resp.Errors, resp.ValidationContainer); apiErr != "" {
			return DownloadResult{}, fmt.Errorf("Microsoft download API: %s", apiErr)
		}
		options = append(options, resp.ProductDownloadOptions...)
	}
	for _, option := range options {
		if option.DownloadType != archType || strings.TrimSpace(option.URI) == "" {
			continue
		}
		parsed, err := url.Parse(option.URI)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return DownloadResult{}, fmt.Errorf("Microsoft returned an invalid ISO URL")
		}
		filename, err := isoFilename(parsed)
		if err != nil {
			return DownloadResult{}, err
		}
		return DownloadResult{URL: option.URI, Filename: filename, Language: languageName}, nil
	}
	return DownloadResult{}, fmt.Errorf("Microsoft returned no %s ISO for %s", archLabel(arch), languageName)
}

func (r *DownloadResolver) primeSession(ctx context.Context, sessionID string) error {
	if _, err := r.get(ctx, r.TagsBase+"/tags?org_id="+url.QueryEscape(r.OrgID)+"&session_id="+url.QueryEscape(sessionID), nil); err != nil {
		return fmt.Errorf("prime download session (tags): %w", err)
	}
	mdtURL := r.OVBase + "/mdt.js?instanceId=" + url.QueryEscape(r.InstanceID) +
		"&PageId=si&session_id=" + url.QueryEscape(sessionID)
	body, err := r.get(ctx, mdtURL, nil)
	if err != nil {
		return fmt.Errorf("prime download session (mdt): %w", err)
	}
	text := string(body)
	wMatch := regexp.MustCompile(`[?&]w=([A-Fa-f0-9]+)`).FindStringSubmatch(text)
	rticksMatch := regexp.MustCompile(`rticks\s*=\s*\\?["']?\+?(\d+)`).FindStringSubmatch(text)
	if len(wMatch) < 2 || len(rticksMatch) < 2 {
		return fmt.Errorf("prime download session: missing ov-df token")
	}
	q := url.Values{}
	q.Set("session_id", sessionID)
	q.Set("CustomerId", r.InstanceID)
	q.Set("PageId", "si")
	q.Set("w", wMatch[1])
	q.Set("mdt", fmt.Sprintf("%d", r.Now().UnixMilli()))
	q.Set("rticks", rticksMatch[1])
	if _, err := r.get(ctx, r.OVBase+"/?"+q.Encode(), nil); err != nil {
		return fmt.Errorf("prime download session (reply): %w", err)
	}
	return nil
}

func (r *DownloadResolver) get(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 160 {
			snippet = snippet[:160]
		}
		return nil, fmt.Errorf("HTTP %d%s", resp.StatusCode, nonEmpty(": "+snippet, snippet))
	}
	return body, nil
}

func nonEmpty(prefixed, value string) string {
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return prefixed
}

func firstAPIError(errs []apiError, container validationContainer) string {
	for _, list := range [][]apiError{errs, container.Errors, container.ErrorList} {
		for _, item := range list {
			if value := strings.TrimSpace(item.Message); value != "" {
				return value
			}
			if value := strings.TrimSpace(item.Value); value != "" {
				return value
			}
			if item.Type != 0 {
				return fmt.Sprintf("error type %d", item.Type)
			}
		}
	}
	return ""
}

func localeAlias(locale string) string {
	key := strings.ToLower(strings.TrimSpace(locale))
	key = strings.ReplaceAll(key, "_", "-")
	if alias, ok := localeLanguageAliases[key]; ok {
		return alias
	}
	if strings.Contains(key, " (") || strings.Contains(key, " ") {
		return key
	}
	if idx := strings.Index(key, "-"); idx > 0 {
		if alias, ok := localeLanguageAliases[key[:idx]]; ok {
			return alias
		}
	}
	return key
}

var localeLanguageAliases = map[string]string{
	"en-us":                   "english",
	"english":                 "english",
	"english (united states)": "english",
	"en-gb":                   "english international",
	"english international":   "english international",
	"ar":                      "arabic", "ar-sa": "arabic", "arabic": "arabic",
	"bg-bg": "bulgarian", "bulgarian": "bulgarian",
	"cs-cz": "czech", "czech": "czech",
	"da-dk": "danish", "danish": "danish",
	"de-de": "german", "de": "german", "german": "german",
	"el-gr": "greek", "greek": "greek",
	"es-es": "spanish", "es": "spanish", "spanish": "spanish",
	"fi-fi": "finnish", "finnish": "finnish",
	"fr-fr": "french", "fr": "french", "french": "french",
	"he-il": "hebrew", "hebrew": "hebrew",
	"hr-hr": "croatian", "croatian": "croatian",
	"hu-hu": "hungarian", "hungarian": "hungarian",
	"it-it": "italian", "it": "italian", "italian": "italian",
	"ja-jp": "japanese", "ja": "japanese", "japanese": "japanese",
	"ko-kr": "korean", "ko": "korean", "korean": "korean",
	"nb-no": "norwegian", "no": "norwegian", "norwegian": "norwegian",
	"nl-nl": "dutch", "nl": "dutch", "dutch": "dutch",
	"pl-pl": "polish", "pl": "polish", "polish": "polish",
	"pt-br": "brazilian portuguese", "brazilian portuguese": "brazilian portuguese",
	"pt-pt": "portuguese", "portuguese": "portuguese",
	"ro-ro": "romanian", "romanian": "romanian",
	"ru-ru": "russian", "ru": "russian", "russian": "russian",
	"sk-sk": "slovak", "slovak": "slovak",
	"sl-si": "slovenian", "slovenian": "slovenian",
	"sr-latn-rs": "serbian latin", "serbian latin": "serbian latin",
	"sv-se": "swedish", "sv": "swedish", "swedish": "swedish",
	"tr-tr": "turkish", "tr": "turkish", "turkish": "turkish",
	"uk-ua": "ukrainian", "ukrainian": "ukrainian",
	"zh-cn": "chinese (simplified)", "chinese (simplified)": "chinese (simplified)",
	"zh-tw": "chinese (traditional)", "chinese (traditional)": "chinese (traditional)",
}

func selectLanguage(entries []skuSession, locale string) ([]skuSession, string, error) {
	target := localeAlias(locale)
	var exact []skuSession
	for _, entry := range entries {
		if strings.ToLower(strings.TrimSpace(entry.sku.Language)) == target ||
			strings.ToLower(strings.TrimSpace(entry.sku.LocalizedLanguage)) == target {
			exact = append(exact, entry)
		}
	}
	if len(exact) > 0 {
		lang := exact[0].sku.LocalizedLanguage
		if lang == "" {
			lang = exact[0].sku.Language
		}
		return exact, lang, nil
	}
	// Fall back to matching a full display name or raw SKU language.
	lowerLocale := strings.ToLower(strings.TrimSpace(locale))
	var loose []skuSession
	for _, entry := range entries {
		if strings.ToLower(strings.TrimSpace(entry.sku.Language)) == lowerLocale ||
			strings.ToLower(strings.TrimSpace(entry.sku.LocalizedLanguage)) == lowerLocale {
			loose = append(loose, entry)
		}
	}
	if len(loose) > 0 {
		lang := loose[0].sku.LocalizedLanguage
		if lang == "" {
			lang = loose[0].sku.Language
		}
		return loose, lang, nil
	}
	available := map[string]bool{}
	for _, entry := range entries {
		if entry.sku.LocalizedLanguage != "" {
			available[entry.sku.LocalizedLanguage] = true
		}
	}
	names := make([]string, 0, len(available))
	for name := range available {
		names = append(names, name)
	}
	sort.Strings(names)
	return nil, "", fmt.Errorf("Windows language %q is not available for this ISO (available: %s)", locale, strings.Join(names, ", "))
}

func downloadTypeForArch(arch string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "", "x64", "amd64", "x86_64":
		return 1, nil
	case "x86", "386", "i386":
		return 0, nil
	case "arm64", "aarch64":
		return 2, nil
	default:
		return 0, fmt.Errorf("unsupported Windows architecture %q: use x64, x86, or arm64", arch)
	}
}

func archLabel(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "", "x64", "amd64", "x86_64":
		return "x64"
	case "x86", "386", "i386":
		return "x86"
	case "arm64", "aarch64":
		return "arm64"
	default:
		return arch
	}
}

func isoFilename(parsed *url.URL) (string, error) {
	filename, err := imageFilenameFromParsedURL(parsed)
	if err != nil {
		return "", err
	}
	return filename, nil
}

// imageFilenameFromParsedURL mirrors cmd/download.go's filename validation.
func imageFilenameFromParsedURL(parsed *url.URL) (string, error) {
	filename := strings.TrimSpace(parsed.Query().Get("filename"))
	if filename == "" {
		filename = pathBase(parsed.Path)
	}
	if filename == "" || filename == "." || filename == "/" {
		return "", fmt.Errorf("ISO download URL has no filename")
	}
	unescaped, err := url.PathUnescape(filename)
	if err != nil {
		return "", fmt.Errorf("ISO download URL has an invalid filename")
	}
	if unescaped == "" || unescaped == "." || unescaped == ".." || strings.ContainsAny(unescaped, `/\`) || strings.ContainsRune(unescaped, 0) {
		return "", fmt.Errorf("ISO download URL has an invalid filename")
	}
	if !strings.HasSuffix(strings.ToLower(unescaped), ".iso") {
		return "", fmt.Errorf("resolved Windows download is not an ISO: %s", unescaped)
	}
	return unescaped, nil
}

func pathBase(p string) string {
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
