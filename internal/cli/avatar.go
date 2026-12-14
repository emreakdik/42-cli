package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/emreakdik/42-cli/internal/api"
	"github.com/emreakdik/42-cli/internal/auth"
	"github.com/emreakdik/42-cli/internal/config"
	"github.com/emreakdik/42-cli/internal/version"
)

const (
	maxAvatarDownloadBytes = 5 << 20 // 5 MB safety cap
	avatarCols             = 14
	avatarRows             = 7
)

var safeAvatarNameRe = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func newAvatarCmd(opts *rootOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "avatar",
		Short: "Manage local cached profile avatars for terminal rendering",
	}

	var setLogin string
	setCmd := &cobra.Command{
		Use:   "set <image-file>",
		Short: "Set a local JPEG or PNG image as your terminal avatar",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			login, err := resolveAvatarLogin(cmd.Context(), opts, setLogin)
			if err != nil {
				return err
			}
			dest, err := saveLocalAvatar(login, args[0])
			if err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Saved avatar for @%s to %s\n", login, dest)
			return nil
		},
	}
	setCmd.Flags().StringVar(&setLogin, "login", "", "42 login to associate the avatar with (defaults to your account)")

	var openLogin string
	openCmd := &cobra.Command{
		Use:   "open",
		Short: "Open your 42 Intra avatar image URL in the browser",
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, cancel := context.WithTimeout(cmd.Context(), 15*time.Second)
			defer cancel()
			client, err := buildAPIClient(opts)
			if err != nil {
				return err
			}
			user, err := fetchUserForAvatar(ctx, client, openLogin)
			if err != nil {
				return err
			}
			avatarURL := user.Image.PreferredAvatarURL()
			if avatarURL == "" {
				return fmt.Errorf("no avatar URL found for @%s", user.Login)
			}
			fmt.Fprintln(cmd.OutOrStdout(), avatarURL)
			return auth.OpenBrowser(avatarURL)
		},
	}
	openCmd.Flags().StringVar(&openLogin, "login", "", "42 login to inspect (defaults to your account)")

	var clearLogin string
	clearCmd := &cobra.Command{
		Use:   "clear",
		Short: "Remove the cached avatar image for a user",
		RunE: func(cmd *cobra.Command, _ []string) error {
			login, err := resolveAvatarLogin(cmd.Context(), opts, clearLogin)
			if err != nil {
				return err
			}
			if err := clearLocalAvatar(login); err != nil {
				return err
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Cleared cached avatar for @%s\n", login)
			return nil
		},
	}
	clearCmd.Flags().StringVar(&clearLogin, "login", "", "42 login to clear (defaults to your account)")

	cmd.AddCommand(setCmd, openCmd, clearCmd)
	return cmd
}

func resolveAvatarLogin(parentCtx context.Context, opts *rootOptions, explicit string) (string, error) {
	if trimmed := strings.TrimSpace(explicit); trimmed != "" {
		return trimmed, nil
	}
	ctx, cancel := context.WithTimeout(parentCtx, 15*time.Second)
	defer cancel()
	client, err := buildAPIClient(opts)
	if err != nil {
		return "", err
	}
	me, err := client.GetMe(ctx)
	if err != nil {
		return "", err
	}
	return me.Login, nil
}

func fetchUserForAvatar(ctx context.Context, client *api.Client, login string) (*api.User, error) {
	if trimmed := strings.TrimSpace(login); trimmed != "" {
		return client.GetUser(ctx, trimmed)
	}
	return client.GetMe(ctx)
}

func avatarCacheBase(login string) (string, string, error) {
	cacheDir, err := config.DefaultCacheDir()
	if err != nil {
		return "", "", err
	}
	safeLogin := safeAvatarNameRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(login)), "_")
	if safeLogin == "" {
		safeLogin = "avatar"
	}
	dir := filepath.Join(cacheDir, "avatars")
	return dir, safeLogin, nil
}

func saveLocalAvatar(login, srcPath string) (string, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return "", fmt.Errorf("open image %s: %w", srcPath, err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, maxAvatarDownloadBytes+1))
	if err != nil {
		return "", fmt.Errorf("read image %s: %w", srcPath, err)
	}
	if len(raw) > maxAvatarDownloadBytes {
		return "", fmt.Errorf("image exceeds maximum size (%d bytes)", maxAvatarDownloadBytes)
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		return "", fmt.Errorf("decode image %s (supported: JPEG, PNG): %w", srcPath, err)
	}

	dir, safeLogin, err := avatarCacheBase(login)
	if err != nil {
		return "", err
	}
	dest := filepath.Join(dir, safeLogin+".img")
	if err := writeAvatarCache(dest, raw); err != nil {
		return "", fmt.Errorf("save avatar cache: %w", err)
	}
	return dest, nil
}

func clearLocalAvatar(login string) error {
	dir, safeLogin, err := avatarCacheBase(login)
	if err != nil {
		return err
	}
	for _, ext := range []string{".img", ".png", ".jpg", ".jpeg"} {
		p := filepath.Join(dir, safeLogin+ext)
		if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", p, err)
		}
	}
	return nil
}

func loadUserAvatar(ctx context.Context, httpClient *http.Client, login, rawURL string, noCache bool) (image.Image, error) {
	dir, safeLogin, err := avatarCacheBase(login)
	if err != nil {
		return nil, err
	}

	if !noCache {
		for _, ext := range []string{".img", ".png", ".jpg", ".jpeg"} {
			candidate := filepath.Join(dir, safeLogin+ext)
			if raw, readErr := os.ReadFile(candidate); readErr == nil && len(raw) > 0 {
				if img, _, decErr := image.Decode(bytes.NewReader(raw)); decErr == nil {
					return img, nil
				}
			}
		}
	}

	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("parse avatar URL: %w", err)
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return nil, fmt.Errorf("unsupported avatar URL scheme %q", parsed.Scheme)
	}

	cachePath := filepath.Join(dir, safeLogin+".img")

	if httpClient == nil {
		httpClient = &http.Client{Timeout: 10 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("create avatar request: %w", err)
	}
	req.Header.Set("User-Agent", "42-cli/"+version.Version)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch avatar: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch avatar failed (HTTP %d)", resp.StatusCode)
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAvatarDownloadBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read avatar body: %w", err)
	}
	if len(raw) > maxAvatarDownloadBytes {
		return nil, errors.New("avatar exceeds maximum allowed size")
	}

	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode avatar image: %w", err)
	}

	_ = writeAvatarCache(cachePath, raw)
	return img, nil
}

func writeAvatarCache(destPath string, data []byte) error {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".avatar-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// renderHalfBlockAvatar downsamples img to cols x (rows*2) pixels using center-crop
// and area averaging, rendering Truecolor Unicode upper half-blocks (▀).
func renderHalfBlockAvatar(img image.Image, cols, rows int) string {
	if img == nil || cols <= 0 || rows <= 0 {
		return ""
	}
	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return ""
	}

	// Terminal cells are roughly 1:2 (width:height), so cols x (rows*2) is visually square when rows*2 == cols*2?
	// Specifically: rows terminal lines have visual height ≈ rows * 2 * charWidth.
	// Using target pixel grid cols x (rows*2) preserves a 1:1 visual aspect when cols == rows*2.
	targetW := cols
	targetH := rows * 2

	// Center-crop source rectangle to match target aspect ratio (1:1 visual when cols == rows*2).
	cropX, cropY, cropW, cropH := bounds.Min.X, bounds.Min.Y, srcW, srcH
	if srcW*targetH > srcH*targetW {
		cropW = (srcH * targetW) / targetH
		if cropW < 1 {
			cropW = 1
		}
		cropX += (srcW - cropW) / 2
	} else if srcH*targetW > srcW*targetH {
		cropH = (srcW * targetH) / targetW
		if cropH < 1 {
			cropH = 1
		}
		cropY += (srcH - cropH) / 2
	}

	var out strings.Builder
	for r := 0; r < rows; r++ {
		if r > 0 {
			out.WriteByte('\n')
		}
		for c := 0; c < cols; c++ {
			r1, g1, b1 := sampleRegionRGB(img, cropX, cropY, cropW, cropH, c, r*2, targetW, targetH)
			r2, g2, b2 := sampleRegionRGB(img, cropX, cropY, cropW, cropH, c, r*2+1, targetW, targetH)
			fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", r1, g1, b1, r2, g2, b2)
		}
		out.WriteString("\x1b[0m")
	}
	return out.String()
}

func sampleRegionRGB(img image.Image, cropX, cropY, cropW, cropH, tx, ty, targetW, targetH int) (uint8, uint8, uint8) {
	x0 := cropX + (tx*cropW)/targetW
	x1 := cropX + ((tx+1)*cropW)/targetW
	y0 := cropY + (ty*cropH)/targetH
	y1 := cropY + ((ty+1)*cropH)/targetH

	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}

	var sumR, sumG, sumB, count uint64
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			cr, cg, cb, ca := img.At(x, y).RGBA()
			// Composite translucent pixels cleanly over neutral dark-gray backdrop.
			if ca == 0 {
				sumR += 24
				sumG += 24
				sumB += 28
			} else {
				sumR += uint64(cr >> 8)
				sumG += uint64(cg >> 8)
				sumB += uint64(cb >> 8)
			}
			count++
		}
	}
	if count == 0 {
		return 0, 0, 0
	}
	return uint8(sumR / count), uint8(sumG / count), uint8(sumB / count)
}
