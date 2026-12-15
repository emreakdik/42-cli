package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/i18n"
	"github.com/emreakdik/42-cli/internal/version"
)

const (
	defaultNormPDFTemplate = "https://raw.githubusercontent.com/42School/norminette/master/pdf/%s.norm.pdf"
	maxPDFDownloadBytes    = 50 << 20 // 50 MB safety cap
)

var validLangCodeRe = regexp.MustCompile(`^[a-z]{2}(_[A-Z]{2})?$`)

func newNormCmd(opts *rootOptions) *cobra.Command {
	var lang string
	var outputPath string
	var noOpen bool
	var urlOnly bool

	cmd := &cobra.Command{
		Use:   "norm",
		Short: i18n.T("cmd.norm.short"),
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runNorm(cmd.Context(), opts, defaultNormPDFTemplate, lang, outputPath, noOpen, urlOnly, cmd.OutOrStdout())
		},
	}
	cmd.Flags().StringVar(&lang, "lang", "en", "Norm PDF language code (e.g., en, fr)")
	cmd.Flags().StringVarP(&outputPath, "output", "o", "", "Save Norm PDF to a custom file path")
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "Download without opening the PDF viewer")
	cmd.Flags().BoolVar(&urlOnly, "url", false, "Print the Norm PDF URL and exit")
	return cmd
}

func runNorm(
	parentCtx context.Context,
	opts *rootOptions,
	urlTemplate string,
	lang string,
	outputPath string,
	noOpen bool,
	urlOnly bool,
	out io.Writer,
) error {
	lang = strings.TrimSpace(lang)
	if !validLangCodeRe.MatchString(lang) {
		return &UserError{
			Message: fmt.Sprintf("Unsupported language code %q.", lang),
			Hint:    "Use a 2-letter language code such as '--lang en' or '--lang fr'.",
		}
	}

	pdfURL := fmt.Sprintf(urlTemplate, lang)
	if urlOnly {
		fmt.Fprintln(out, pdfURL)
		return nil
	}

	destPath := outputPath
	fileMode := os.FileMode(0o644)
	if destPath == "" {
		baseDir, err := resolvePDFBaseDir()
		if err != nil {
			return err
		}
		destPath = filepath.Join(baseDir, fmt.Sprintf("%s.norm.pdf", lang))
		fileMode = 0o600
	}

	useCache := outputPath == "" && (opts == nil || !opts.noCache)
	if useCache {
		if st, err := os.Stat(destPath); err == nil && st.Size() > 5 {
			fmt.Fprintf(out, "Using cached 42 Norm PDF: %s\n", destPath)
			if noOpen {
				return nil
			}
			return openLocalPath(destPath)
		}
	}

	ctx, cancel := context.WithTimeout(parentCtx, 45*time.Second)
	defer cancel()

	fmt.Fprintf(out, "Downloading 42 Norm PDF (%s)...\n", lang)
	httpClient := &http.Client{Timeout: 30 * time.Second}
	if err := downloadPDF(ctx, httpClient, pdfURL, destPath, fileMode); err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			return &UserError{
				Message: fmt.Sprintf("42 Norm PDF is not available for language %q.", lang),
				Hint:    "Try '--lang en' or '--lang fr'.",
				Cause:   err,
			}
		}
		return err
	}
	fmt.Fprintf(out, "Saved to %s\n", destPath)

	if noOpen {
		return nil
	}
	return openLocalPath(destPath)
}

func downloadPDF(ctx context.Context, httpClient *http.Client, rawURL, destPath string, perm os.FileMode) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("parse PDF URL: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return fmt.Errorf("refusing unsupported PDF URL scheme %q", parsed.Scheme)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("create PDF download request: %w", err)
	}
	req.Header.Set("User-Agent", "42-cli/"+version.Version)

	resp, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("download PDF: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download PDF failed (HTTP %d)", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPDFDownloadBytes+1))
	if err != nil {
		return fmt.Errorf("read PDF body: %w", err)
	}
	if len(data) > maxPDFDownloadBytes {
		return fmt.Errorf("PDF exceeds maximum allowed size (%d bytes)", maxPDFDownloadBytes)
	}
	if !bytes.HasPrefix(data, []byte("%PDF-")) {
		return errors.New("downloaded file does not have a valid %PDF- header")
	}

	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".pdf-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod PDF file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write PDF file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close PDF file: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return fmt.Errorf("save PDF to %s: %w", destPath, err)
	}
	cleanup = false
	return nil
}

func openLocalPath(path string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		cmd = exec.Command("xdg-open", path)
	case "darwin":
		cmd = exec.Command("open", path)
	default:
		return fmt.Errorf("opening files is unsupported on %s", runtime.GOOS)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	return nil
}
