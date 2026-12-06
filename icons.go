// Copyright (c) Harrison Jones <harrison@hhj.me>
// SPDX-License-Identifier: MIT

package main

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	iconsDirName    = "icons"
	maxIconBaseSize = 80
)

var (
	unsafeIconNameChars = regexp.MustCompile(`[^A-Za-z0-9_-]+`)
	iconExtensions      = map[string]bool{
		".apng": true,
		".avif": true,
		".bmp":  true,
		".gif":  true,
		".ico":  true,
		".jpeg": true,
		".jpg":  true,
		".png":  true,
		".svg":  true,
		".webp": true,
	}
)

// resolveSiteIcons populates each site's IconURL. HTTP(S) icons are used
// directly; local images are copied into localWebRoot/icons.
func resolveSiteIcons(sites []Site, configDir, localWebRoot string) error {
	for i := range sites {
		sites[i].IconURL = ""

		icon := strings.TrimSpace(sites[i].Icon)
		if icon == "" {
			continue
		}

		isURL, err := isHTTPURL(icon)
		if err != nil {
			return fmt.Errorf("site %q icon: %w", sites[i].Subdomain, err)
		}
		if isURL {
			sites[i].IconURL = icon
			continue
		}

		iconURL, err := copyLocalIcon(icon, sites[i].Subdomain, configDir, localWebRoot)
		if err != nil {
			return fmt.Errorf("site %q icon: %w", sites[i].Subdomain, err)
		}
		sites[i].IconURL = iconURL
	}
	return nil
}

func isHTTPURL(raw string) (bool, error) {
	lower := strings.ToLower(raw)
	looksHTTP := strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:")

	u, err := url.Parse(raw)
	if err != nil {
		if looksHTTP {
			return true, fmt.Errorf("invalid icon URL %q: %w", raw, err)
		}
		return false, nil
	}

	if !strings.EqualFold(u.Scheme, "http") && !strings.EqualFold(u.Scheme, "https") {
		return false, nil
	}
	if u.Host == "" {
		return true, fmt.Errorf("invalid icon URL %q: missing host", raw)
	}
	return true, nil
}

func copyLocalIcon(iconPath, subdomain, configDir, localWebRoot string) (string, error) {
	source := iconPath
	if !filepath.IsAbs(source) {
		source = filepath.Join(configDir, filepath.FromSlash(source))
	}
	source = filepath.Clean(source)

	info, err := os.Stat(source)
	if err != nil {
		return "", fmt.Errorf("cannot access local image %q: %w", source, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("local image %q is not a regular file", source)
	}
	if info.Size() == 0 {
		return "", fmt.Errorf("local image %q is empty", source)
	}

	filename, err := iconFilename(subdomain, source)
	if err != nil {
		return "", err
	}

	iconsDir := filepath.Join(localWebRoot, iconsDirName)
	if err := os.MkdirAll(iconsDir, 0o755); err != nil {
		return "", fmt.Errorf("create icons directory %q: %w", iconsDir, err)
	}
	// Do not follow a pre-existing symlink out of the webroot.
	dirInfo, err := os.Lstat(iconsDir)
	if err != nil {
		return "", fmt.Errorf("inspect icons directory %q: %w", iconsDir, err)
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("icons path %q is not a real directory", iconsDir)
	}

	dest, err := iconDestination(iconsDir, filename)
	if err != nil {
		return "", err
	}
	if err := copyFile(source, dest, iconsDir); err != nil {
		return "", err
	}

	return iconsDirName + "/" + filename, nil
}

func iconFilename(subdomain, source string) (string, error) {
	ext := strings.ToLower(filepath.Ext(source))
	if !iconExtensions[ext] {
		return "", fmt.Errorf("unsupported icon extension %q for %q (supported: %s)", ext, source, supportedIconExtensions())
	}

	base := unsafeIconNameChars.ReplaceAllString(subdomain, "-")
	base = strings.Trim(base, "-_")
	if base == "" {
		base = "site"
	}
	if len(base) > maxIconBaseSize {
		base = strings.TrimRight(base[:maxIconBaseSize], "-_")
	}
	if base == "" {
		base = "site"
	}
	if isWindowsReservedName(base) {
		base = "_" + base
	}

	return base + ext, nil
}

func supportedIconExtensions() string {
	exts := make([]string, 0, len(iconExtensions))
	for ext := range iconExtensions {
		exts = append(exts, ext)
	}
	// Keep error messages deterministic.
	sort.Strings(exts)
	return strings.Join(exts, ", ")
}

func isWindowsReservedName(name string) bool {
	upper := strings.ToUpper(name)
	switch upper {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) {
		return upper[3] >= '1' && upper[3] <= '9'
	}
	return false
}

func iconDestination(iconsDir, filename string) (string, error) {
	if filename == "" || filename != filepath.Base(filename) || strings.ContainsAny(filename, `/\\`) {
		return "", fmt.Errorf("unsafe icon filename %q", filename)
	}

	dest := filepath.Join(iconsDir, filename)
	rel, err := filepath.Rel(iconsDir, dest)
	if err != nil || rel == ".." || filepath.IsAbs(rel) || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("icon destination %q escapes icons directory", dest)
	}
	return dest, nil
}

func copyFile(source, dest, iconsDir string) error {
	in, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("open local image %q: %w", source, err)
	}
	defer in.Close()

	tmp, err := os.CreateTemp(iconsDir, ".icon-*")
	if err != nil {
		return fmt.Errorf("create temporary icon in %q: %w", iconsDir, err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		tmp.Close()
		if !committed {
			os.Remove(tmpName)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		return fmt.Errorf("copy local image %q: %w", source, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync copied icon %q: %w", tmpName, err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fmt.Errorf("set permissions on copied icon %q: %w", tmpName, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close copied icon %q: %w", tmpName, err)
	}

	if destInfo, err := os.Lstat(dest); err == nil && destInfo.IsDir() {
		return fmt.Errorf("icon destination %q is a directory", dest)
	}
	if err := os.Remove(dest); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("replace existing icon %q: %w", dest, err)
	}
	if err := os.Rename(tmpName, dest); err != nil {
		return fmt.Errorf("move copied icon into place at %q: %w", dest, err)
	}
	committed = true
	return nil
}
