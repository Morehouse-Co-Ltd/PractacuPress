// Package safezip reads and extracts untrusted zip archives.
//
// The same archive format is accepted for extension packages and theme packages,
// and the hard part is identical in both: entry names are attacker controlled, and
// a Windows host reinterprets characters a POSIX name treats as literal. This
// package owns that one implementation so a hardening fix cannot land in the
// extension installer and miss the theme installer.
package safezip

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Sentinel errors. Callers map them onto their own domain errors.
var (
	// ErrInvalid marks a malformed or unsafe archive.
	ErrInvalid = errors.New("safezip: invalid archive")
	// ErrTooLarge marks an archive that exceeds an upload or unpacked bound.
	ErrTooLarge = errors.New("safezip: archive too large")
)

// Read bounds an upload before the zip reader ever sees it.
//
// maxBytes is the compressed size ceiling. A non-positive value falls back to
// DefaultMaxBytes so a caller that forgot to configure a limit still gets one.
func Read(reader io.Reader, maxBytes int64) ([]byte, error) {
	if reader == nil {
		return nil, fmt.Errorf("%w: the archive is empty", ErrInvalid)
	}
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read archive: %v", ErrInvalid, err)
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: exceeds %d bytes", ErrTooLarge, maxBytes)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("%w: the archive is empty", ErrInvalid)
	}
	return data, nil
}

// DefaultMaxBytes is the fallback upload ceiling used by Read.
const DefaultMaxBytes int64 = 32 << 20

// Limits bounds one extraction.
type Limits struct {
	// MaxFiles bounds the number of regular files. Non-positive uses DefaultMaxFiles.
	MaxFiles int
	// MaxUnpacked bounds the sum of the declared entry sizes. Non-positive uses
	// DefaultMaxUnpacked.
	MaxUnpacked int64
}

// Default extraction bounds.
const (
	DefaultMaxFiles      = 300
	DefaultMaxUnpacked   = 64 << 20
	DefaultMaxEntryBytes = 32 << 20
)

// Extract validates and extracts every regular file of the archive into
// destination, which must already exist.
//
// Every entry name is validated before anything is written: traversal, absolute
// paths, symbolic links, Windows reserved names and alternate data stream colons
// are rejected. Sizes are taken from the header as both a limit and an
// expectation, so a lying header is caught instead of trusted.
func Extract(archive *zip.Reader, destination string, limits Limits) (int, error) {
	if archive == nil {
		return 0, fmt.Errorf("%w: no archive", ErrInvalid)
	}
	if strings.TrimSpace(destination) == "" {
		return 0, errors.New("safezip: extraction destination is required")
	}
	maxFiles := limits.MaxFiles
	if maxFiles <= 0 {
		maxFiles = DefaultMaxFiles
	}
	maxUnpacked := limits.MaxUnpacked
	if maxUnpacked <= 0 {
		maxUnpacked = DefaultMaxUnpacked
	}

	files := 0
	var unpacked int64
	for _, entry := range archive.File {
		name, isDir, err := SafeName(entry.Name)
		if err != nil {
			return 0, err
		}
		if isDir {
			continue
		}
		files++
		if files > maxFiles {
			return 0, fmt.Errorf("%w: the archive contains more than %d files", ErrInvalid, maxFiles)
		}
		info := entry.FileInfo()
		if info.Mode()&os.ModeSymlink != 0 {
			return 0, fmt.Errorf("%w: %q is a symbolic link", ErrInvalid, entry.Name)
		}
		if !info.Mode().IsRegular() {
			return 0, fmt.Errorf("%w: %q is not a regular file", ErrInvalid, entry.Name)
		}
		size := int64(entry.UncompressedSize64)
		if size < 0 || size > DefaultMaxEntryBytes {
			return 0, fmt.Errorf("%w: %q is too large", ErrTooLarge, entry.Name)
		}
		if unpacked+size > maxUnpacked {
			return 0, fmt.Errorf("%w: the unpacked archive would exceed %d bytes", ErrTooLarge, maxUnpacked)
		}
		target := filepath.Join(destination, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return 0, fmt.Errorf("safezip: create archive directory: %w", err)
		}
		written, err := WriteEntry(entry, target, size)
		if err != nil {
			return 0, err
		}
		unpacked += written
	}
	return files, nil
}

// WriteEntry writes one file with the declared size as both a limit and an
// expectation, so an entry whose header lies is rejected rather than trusted.
func WriteEntry(entry *zip.File, target string, size int64) (int64, error) {
	source, err := entry.Open()
	if err != nil {
		return 0, fmt.Errorf("%w: open %q: %v", ErrInvalid, entry.Name, err)
	}
	defer source.Close()

	file, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return 0, fmt.Errorf("safezip: create archive file: %w", err)
	}
	written, copyErr := io.Copy(file, io.LimitReader(source, size+1))
	closeErr := file.Close()
	if copyErr != nil {
		return 0, fmt.Errorf("%w: extract %q: %v", ErrInvalid, entry.Name, copyErr)
	}
	if closeErr != nil {
		return 0, fmt.Errorf("safezip: write archive file: %w", closeErr)
	}
	if written != size {
		return 0, fmt.Errorf("%w: %q has an inconsistent size", ErrInvalid, entry.Name)
	}
	return written, nil
}

// reservedWindowsNames are the device names Windows refuses (or silently
// rewrites) in any directory. An archive extracted on a Windows host must not
// contain them, and the same name is a trap for a later Windows build.
var reservedWindowsNames = map[string]struct{}{
	"CON": {}, "PRN": {}, "AUX": {}, "NUL": {},
	"COM1": {}, "COM2": {}, "COM3": {}, "COM4": {}, "COM5": {},
	"COM6": {}, "COM7": {}, "COM8": {}, "COM9": {},
	"LPT1": {}, "LPT2": {}, "LPT3": {}, "LPT4": {}, "LPT5": {},
	"LPT6": {}, "LPT7": {}, "LPT8": {}, "LPT9": {},
}

// SafeName normalises and validates one entry name. It returns the clean
// slash-separated name and whether the entry is a directory.
func SafeName(raw string) (string, bool, error) {
	invalid := func(reason string) (string, bool, error) {
		return "", false, fmt.Errorf("%w: %q %s", ErrInvalid, raw, reason)
	}
	if raw == "" {
		return invalid("is empty")
	}
	if strings.ContainsRune(raw, 0) || strings.ContainsRune(raw, ':') {
		return invalid("contains a forbidden character")
	}
	// Windows zippers (PowerShell's Compress-Archive among them) store directory
	// separators as backslashes even though the zip spec says "/". Normalise
	// first, then apply the same traversal and reserved-name checks as a POSIX
	// name, so an archive built on Windows installs identically on Linux and
	// vice versa.
	raw = strings.ReplaceAll(raw, `\`, "/")
	if strings.HasPrefix(raw, "/") {
		return invalid("is an absolute path")
	}
	isDir := strings.HasSuffix(raw, "/")
	name := strings.TrimSuffix(raw, "/")
	if name == "" {
		return invalid("is empty")
	}
	clean := path.Clean(name)
	if clean != name || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return invalid("escapes the archive root")
	}
	for _, segment := range strings.Split(clean, "/") {
		if err := validateSegment(segment); err != nil {
			return invalid(err.Error())
		}
	}
	return clean, isDir, nil
}

// validateSegment rejects one path element that Windows would reinterpret.
func validateSegment(segment string) error {
	if segment == "" || segment == "." || segment == ".." {
		return errors.New("contains an empty or relative segment")
	}
	if strings.HasSuffix(segment, ".") || strings.HasSuffix(segment, " ") {
		return errors.New("ends with a dot or a space")
	}
	base := segment
	if index := strings.IndexByte(base, '.'); index >= 0 {
		base = base[:index]
	}
	if _, reserved := reservedWindowsNames[strings.ToUpper(base)]; reserved {
		return errors.New("uses a reserved device name")
	}
	for _, r := range segment {
		if r < 0x20 || r == 0x7f {
			return errors.New("contains a control character")
		}
	}
	return nil
}
