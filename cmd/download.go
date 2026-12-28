package cmd

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"charm.land/huh/v2"
	"github.com/hazembook/kdeploy/internal/ui"
	"github.com/hazembook/kdeploy/pkg/config"
	"github.com/hazembook/kdeploy/pkg/hypervisor"
	"github.com/hazembook/kdeploy/pkg/windows"
	"github.com/spf13/cobra"
)

type catalogEntry struct {
	Key            string
	Name           string
	URL            string
	Windows        *windows.DownloadProduct
	FollowRedirect bool
}

type downloadSelection struct {
	URL            string
	Windows        *windows.DownloadProduct
	FollowRedirect bool
	Key            string
}

func buildCatalog() []catalogEntry {
	arch := runtime.GOARCH
	rockyArch := "x86_64"
	ubuntuArch := "amd64"
	debianArch := "amd64"
	if arch == "arm64" {
		rockyArch = "aarch64"
		ubuntuArch = "arm64"
		debianArch = "arm64"
	}
	win10 := &windows.DownloadProduct{
		Key:        "windows10",
		Name:       "Windows 10 22H2 (x64 ISO)",
		EditionIDs: []int{2618},
		PageURL:    "https://www.microsoft.com/en-us/software-download/windows10",
	}
	win11 := &windows.DownloadProduct{
		Key:        "windows11",
		Name:       "Windows 11 (x64 ISO)",
		EditionIDs: []int{3813, 3816},
		PageURL:    "https://www.microsoft.com/en-us/software-download/windows11",
	}
	return []catalogEntry{
		{Key: "rocky10", Name: "Rocky Linux 10 (latest)", URL: fmt.Sprintf("https://dl.rockylinux.org/pub/rocky/10/images/%s/Rocky-10-GenericCloud-Base.latest.%s.qcow2", rockyArch, rockyArch)},
		{Key: "rocky9", Name: "Rocky Linux 9 (latest)", URL: fmt.Sprintf("https://dl.rockylinux.org/pub/rocky/9/images/%s/Rocky-9-GenericCloud-Base.latest.%s.qcow2", rockyArch, rockyArch)},
		{Key: "rocky8", Name: "Rocky Linux 8 (latest)", URL: fmt.Sprintf("https://dl.rockylinux.org/pub/rocky/8/images/%s/Rocky-8-GenericCloud-Base.latest.%s.qcow2", rockyArch, rockyArch)},
		{Key: "ubuntu2404", Name: "Ubuntu 24.04 LTS (Noble)", URL: fmt.Sprintf("https://cloud-images.ubuntu.com/noble/current/noble-server-cloudimg-%s.img", ubuntuArch)},
		{Key: "ubuntu2204", Name: "Ubuntu 22.04 LTS (Jammy)", URL: fmt.Sprintf("https://cloud-images.ubuntu.com/jammy/current/jammy-server-cloudimg-%s.img", ubuntuArch)},
		{Key: "ubuntu2004", Name: "Ubuntu 20.04 LTS (Focal)", URL: fmt.Sprintf("https://cloud-images.ubuntu.com/focal/current/focal-server-cloudimg-%s.img", ubuntuArch)},
		{Key: "debian13", Name: "Debian 13 (Trixie)", URL: fmt.Sprintf("https://cloud.debian.org/images/cloud/trixie/latest/debian-13-generic-%s.qcow2", debianArch)},
		{Key: "debian12", Name: "Debian 12 (Bookworm)", URL: fmt.Sprintf("https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-generic-%s.qcow2", debianArch)},
		{Key: "debian11", Name: "Debian 11 (Bullseye)", URL: fmt.Sprintf("https://cloud.debian.org/images/cloud/bullseye/latest/debian-11-generic-%s.qcow2", debianArch)},
		{Key: "windows10", Name: "Windows 10 22H2 (x64 ISO)", Windows: win10},
		{Key: "windows11", Name: "Windows 11 (x64 ISO)", Windows: win11},
		{Key: "windows11-eval", Name: "Windows 11 Enterprise Evaluation (ISO)", URL: "https://go.microsoft.com/fwlink/?LinkId=2382600&clcid=0x409&culture=en-us&country=us", FollowRedirect: true},
	}
}

var downloadCmd = &cobra.Command{
	Use:   "download [key|url]",
	Short: "Download a cloud or Windows image",
	Long: `Download an image from the built-in catalog or a custom URL.

Linux cloud images: rocky10, rocky9, rocky8, ubuntu2404, ubuntu2204,
ubuntu2004, debian13, debian12, debian11
Windows install ISOs: windows10, windows11, windows11-eval
  Windows 10 and 11 links are resolved from Microsoft's official download
  service; use --lang to choose the ISO language. Windows 7 is not offered
  for download because Microsoft no longer distributes it; supply your own
  ISO with --url or place it in the image library.
  Microsoft license terms apply; no product key or activation is included.

Use --url to download from a custom URL, or pass a key/URL as an argument.
Run without arguments for an interactive picker. --yes requires a key or URL.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		u := ui.New()
		listFlag, _ := cmd.Flags().GetBool("list")
		urlFlag, _ := cmd.Flags().GetString("url")
		lang, _ := cmd.Flags().GetString("lang")
		arch, _ := cmd.Flags().GetString("arch")

		if listFlag {
			renderDownloadCatalog(u)
			return nil
		}

		if len(args) == 0 && urlFlag == "" {
			if skipConfirm {
				return fmt.Errorf("download --yes needs an image key or URL; run `kdeploy download --list` to see available images")
			}
			if !u.CanPrompt() {
				return fmt.Errorf("%w: pass an image key or URL, or use --list", ui.ErrNonInteractive)
			}
		}

		cfg, err := config.Load(cfgFile)
		if err != nil {
			return fmt.Errorf("config: %w", err)
		}
		imgPath := config.ExpandPath(cfg.ImagePath)
		if imagePath != "" {
			imgPath = config.ExpandPath(imagePath)
		}
		if err := ensureDir(imgPath); err != nil {
			return fmt.Errorf("image library: %w", err)
		}
		useSudo := hypervisor.NeedsPrivilegedPath(imgPath)

		catalog := buildCatalog()
		var selection downloadSelection
		switch {
		case len(args) == 1:
			selection, err = selectionFromArg(catalog, args[0])
			if err != nil {
				return err
			}
		case urlFlag != "":
			selection = downloadSelection{URL: strings.TrimSpace(urlFlag)}
		default:
			selection, err = pickDownloadImage(cmd.Context(), u, catalog)
			if err != nil {
				return err
			}
		}

		rawURL, err := resolveDownloadSelection(cmd.Context(), selection, lang, arch)
		if err != nil {
			return err
		}
		rawURL = strings.TrimSpace(rawURL)

		filename, err := imageFilenameFromURL(rawURL)
		if err != nil {
			return err
		}
		dest := filepath.Join(imgPath, filename)
		if _, err := confirmDownloadOverwrite(cmd.Context(), u, dest, filename); err != nil {
			return err
		}
		if selection.Windows != nil || selection.FollowRedirect {
			fmt.Fprintln(os.Stderr, "Note: Microsoft Windows license terms apply; no product key or activation is included.")
		}
		if err := downloadFileWithOptions(rawURL, imgPath, useSudo); err != nil {
			return err
		}

		u.KV("Downloaded", dest)
		return nil
	},
}

func renderDownloadCatalog(u *ui.UI) {
	entries := buildCatalog()
	rows := make([][]string, 0, len(entries))
	for _, entry := range entries {
		rows = append(rows, []string{entry.Key, entry.Name})
	}
	u.Heading("Available images")
	u.Table([]string{"Key", "Image"}, rows)
}

func resolveDownloadArg(catalog []catalogEntry, value string) (string, error) {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "://") {
		return value, nil
	}
	for _, entry := range catalog {
		if entry.Key == value {
			if entry.Windows != nil {
				return "", fmt.Errorf("image key %q is resolved at download time; use `kdeploy download %s`", entry.Key, entry.Key)
			}
			return entry.URL, nil
		}
	}
	return "", fmt.Errorf("unknown image key %q; run `kdeploy download --list` to see available images", value)
}

func lookupDownloadEntry(catalog []catalogEntry, key string) (catalogEntry, bool) {
	for _, entry := range catalog {
		if entry.Key == key {
			return entry, true
		}
	}
	return catalogEntry{}, false
}

func selectionFromArg(catalog []catalogEntry, value string) (downloadSelection, error) {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "://") {
		return downloadSelection{URL: value}, nil
	}
	entry, ok := lookupDownloadEntry(catalog, value)
	if !ok {
		return downloadSelection{}, fmt.Errorf("unknown image key %q; run `kdeploy download --list` to see available images", value)
	}
	return selectionFromEntry(entry), nil
}

func selectionFromEntry(entry catalogEntry) downloadSelection {
	return downloadSelection{
		URL:            entry.URL,
		Windows:        entry.Windows,
		FollowRedirect: entry.FollowRedirect,
		Key:            entry.Key,
	}
}

func resolveDownloadSelection(ctx context.Context, selection downloadSelection, lang, arch string) (string, error) {
	if selection.Windows != nil {
		result, err := windows.DefaultDownloadResolver().Resolve(ctx, *selection.Windows, lang, arch)
		if err != nil {
			return "", err
		}
		return result.URL, nil
	}
	if selection.FollowRedirect {
		return resolveRedirectURL(ctx, selection.URL)
	}
	return strings.TrimSpace(selection.URL), nil
}

func resolveRedirectURL(ctx context.Context, rawURL string) (string, error) {
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, strings.TrimSpace(rawURL), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode >= http.StatusBadRequest {
		if resp != nil {
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSpace(rawURL), nil)
		if err != nil {
			return "", err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36")
		req.Header.Set("Range", "bytes=0-0")
		resp, err = client.Do(req)
	}
	if err != nil {
		return "", fmt.Errorf("resolve download redirect: %w", err)
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= http.StatusBadRequest {
		return "", fmt.Errorf("resolve download redirect: HTTP %d", resp.StatusCode)
	}
	if resp.Request == nil || resp.Request.URL == nil {
		return "", fmt.Errorf("resolve download redirect: no final URL")
	}
	return resp.Request.URL.String(), nil
}

func pickDownloadImage(ctx context.Context, u *ui.UI, catalog []catalogEntry) (downloadSelection, error) {
	if len(catalog) == 0 {
		return downloadSelection{}, fmt.Errorf("no catalog images available")
	}

	choice := catalog[0].Key
	options := make([]huh.Option[string], 0, len(catalog)+1)
	for _, entry := range catalog {
		options = append(options, huh.NewOption(
			fmt.Sprintf("%s  (%s)", entry.Name, entry.Key),
			entry.Key,
		))
	}
	options = append(options, huh.NewOption("Custom URL…", customDownloadChoice))

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewSelect[string]().
				Title("Download an image").
				Description("Choose a catalog image or enter a custom URL.").
				Options(options...).
				Value(&choice).
				Height(16),
		).Title("Catalog"),
	)
	if err := u.RunForm(ctx, form); err != nil {
		return downloadSelection{}, err
	}

	if choice != customDownloadChoice {
		entry, ok := lookupDownloadEntry(catalog, choice)
		if !ok {
			return downloadSelection{}, fmt.Errorf("unknown catalog image %q", choice)
		}
		return selectionFromEntry(entry), nil
	}

	var rawURL string
	form = huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Image URL").
				Description("An http or https URL to a .qcow2, .img, or .iso file.").
				Value(&rawURL).
				Validate(func(value string) error {
					_, err := imageFilenameFromURL(value)
					return err
				}),
		),
	)
	if err := u.RunForm(ctx, form); err != nil {
		return downloadSelection{}, err
	}
	return downloadSelection{URL: strings.TrimSpace(rawURL)}, nil
}

func confirmDownloadOverwrite(ctx context.Context, u *ui.UI, dest, filename string) (bool, error) {
	if _, err := os.Stat(dest); err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("inspect %s: %w", dest, err)
	}
	if skipConfirm {
		return true, nil
	}
	if !u.CanPrompt() {
		return false, fmt.Errorf("%w: %s already exists; use --yes to overwrite", ui.ErrNonInteractive, filename)
	}

	overwrite := false
	if err := u.Confirm(ctx, fmt.Sprintf("%s already exists. Overwrite?", filename), &overwrite); err != nil {
		return false, err
	}
	if !overwrite {
		return false, fmt.Errorf("download cancelled")
	}
	return true, nil
}

// downloadFileWithOptions downloads rawURL into destDir. Callers decide the
// overwrite policy first; the native downloader keeps its resume behavior.
func downloadFileWithOptions(rawURL, destDir string, useSudo bool) error {
	rawURL = strings.TrimSpace(rawURL)
	filename, err := imageFilenameFromURL(rawURL)
	if err != nil {
		return err
	}
	dest := filepath.Join(destDir, filename)
	if _, err := os.Stat(dest); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect %s: %w", dest, err)
	}

	fmt.Fprintf(os.Stderr, "Downloading: %s\n", filename)
	fmt.Fprintf(os.Stderr, "   From: %s\n", rawURL)
	fmt.Fprintf(os.Stderr, "   To:   %s\n", dest)

	var cmd *exec.Cmd
	switch {
	case commandExists("aria2c"):
		// Parallel connections + resume; fall back to wget/curl elsewhere.
		args := []string{
			"aria2c", "-x", "8", "-s", "8", "-k", "1M", "-c",
			"--min-download-limit-rate=10K",
			"--max-tries=5", "--retry-wait=3",
			"--file-allocation=none",
			"--console-log-level=warn", "--summary-interval=10",
			rawURL, "-d", destDir, "-o", filename,
		}
		if useSudo {
			cmd = exec.Command("sudo", args...)
		} else {
			cmd = exec.Command(args[0], args[1:]...)
		}
	case commandExists("wget"):
		args := []string{"wget", "-c", "--progress=bar:force", rawURL, "-O", dest}
		if useSudo {
			cmd = exec.Command("sudo", args...)
		} else {
			cmd = exec.Command(args[0], args[1:]...)
		}
	case commandExists("curl"):
		args := []string{"curl", "-L", "-C", "-", "--progress-bar", rawURL, "-o", dest}
		if useSudo {
			cmd = exec.Command("sudo", args...)
		} else {
			cmd = exec.Command(args[0], args[1:]...)
		}
	default:
		return fmt.Errorf("neither aria2c, wget nor curl found — install one to download images")
	}

	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		if useSudo {
			_ = exec.Command("sudo", "rm", "-f", dest+".aria2").Run()
		} else {
			_ = os.Remove(dest + ".aria2")
		}
		return fmt.Errorf("download failed: %w", err)
	}

	if useSudo {
		exec.Command("sudo", "chmod", "644", dest).Run()
	} else {
		os.Chmod(dest, 0644)
	}

	fmt.Fprintln(os.Stderr, "   Download complete.")
	return nil
}

func imageFilenameFromURL(rawURL string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("image URL must be an http or https URL: %q", rawURL)
	}
	filename := path.Base(parsed.EscapedPath())
	if filename == "" || filename == "." || filename == "/" {
		return "", fmt.Errorf("image URL must include a filename: %q", rawURL)
	}
	unescaped, err := url.PathUnescape(filename)
	if err != nil {
		return "", fmt.Errorf("image URL contains an invalid filename: %q", rawURL)
	}
	filename = unescaped
	if filename == "" || filename == "." || filename == ".." || strings.ContainsAny(filename, `/\`) {
		return "", fmt.Errorf("image URL must include a plain filename: %q", rawURL)
	}
	if strings.ContainsRune(filename, 0) {
		return "", fmt.Errorf("image URL must include a plain filename: %q", rawURL)
	}
	return filename, nil
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func init() {
	rootCmd.AddCommand(downloadCmd)
	addImagePathFlag(downloadCmd)
	downloadCmd.Flags().BoolP("list", "l", false, "List available images")
	downloadCmd.Flags().String("url", "", "Download from a custom URL")
	downloadCmd.Flags().String("lang", "en-us", "Windows ISO language code or name (default en-us)")
	downloadCmd.Flags().String("arch", "x64", "Windows ISO architecture: x64, x86, or arm64")
}
