package extensions

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/practacu/practacu-press/internal/platform/safezip"
	"github.com/practacu/practacu-press/internal/plugins"
)

// ImportZip installs one extension package from a zip stream.
//
// The archive is untrusted input, so every entry name is validated before it is
// written: traversal, absolute paths, symbolic links, Windows reserved names and
// alternate data stream colons are rejected. The package is unpacked into a
// dot-prefixed staging directory inside the package root, validated, and only
// then renamed into place, so a rejected upload never leaves a half installed
// directory behind. Replacing an existing id keeps its enable state.
func (m *Manager) ImportZip(reader io.Reader, maxBytes int64) (Extension, error) {
	if maxBytes <= 0 {
		maxBytes = m.maxPackage
	}
	data, err := readPackage(reader, maxBytes)
	if err != nil {
		return Extension{}, err
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return Extension{}, fmt.Errorf("%w: not a zip archive: %v", ErrInvalidPackage, err)
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	staging, err := os.MkdirTemp(m.root, ".incoming-*")
	if err != nil {
		return Extension{}, fmt.Errorf("extensions: create staging directory: %w", err)
	}
	staged := true
	defer func() {
		if staged {
			_ = os.RemoveAll(staging)
		}
	}()

	manifest, err := unpackArchive(archive, staging, m.maxFiles, m.maxUnpacked)
	if err != nil {
		return Extension{}, err
	}
	// Beta 1.2 contract D: record the digest of the manifest exactly as unpacked,
	// inside the package directory and before it becomes visible. The installer is
	// the only writer, so "verified" means "this server unpacked these bytes".
	if _, err := plugins.WriteManifestSidecar(staging, m.now()); err != nil {
		return Extension{}, fmt.Errorf("extensions: record manifest integrity: %w", err)
	}
	destination, err := m.extensionDir(manifest.ID)
	if err != nil {
		return Extension{}, fmt.Errorf("%w: id %q", ErrInvalidPackage, manifest.ID)
	}

	// A new package starts enabled; an upgrade keeps the previous decision.
	enabled := true
	if status, ok := m.host.Get(manifest.ID); ok {
		enabled = status.State == plugins.StateEnabled
	} else if decision, ok := m.state[manifest.ID]; ok {
		enabled = decision.Enabled
	}

	// The host must not keep a compiled module pointing at a directory this import
	// is about to replace.
	if _, installed := m.host.Get(manifest.ID); installed {
		if err := m.host.Remove(manifest.ID); err != nil {
			return Extension{}, fmt.Errorf("extensions: unload previous %s: %w", manifest.ID, err)
		}
	}

	backup, backupErr := m.moveAside(destination)
	if backupErr != nil {
		return Extension{}, backupErr
	}
	restore := func() {
		if backup == "" {
			return
		}
		_ = os.RemoveAll(destination)
		if err := os.Rename(backup, destination); err != nil {
			m.logger.Error("restoring the previous extension package failed",
				"extension", manifest.ID, "error", err)
			return
		}
		if _, err := m.host.Install(destination); err != nil {
			m.logger.Error("reinstalling the previous extension package failed",
				"extension", manifest.ID, "error", err)
		}
	}

	if err := os.Rename(staging, destination); err != nil {
		// The staging directory still exists, so the deferred cleanup removes it.
		restore()
		return Extension{}, fmt.Errorf("extensions: move package into place: %w", err)
	}
	staged = false

	status, err := m.host.Install(destination)
	if err != nil {
		if backup != "" {
			restore()
		} else {
			_ = os.RemoveAll(destination)
		}
		return Extension{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	if enabled {
		status, err = m.host.Enable(manifest.ID)
	} else {
		status, err = m.host.Disable(manifest.ID)
	}
	if err != nil {
		m.logger.Warn("applying the extension enable state failed",
			"extension", manifest.ID, "error", err)
		// Enable/Disable may have left the package unloaded; report and persist what
		// the host actually holds instead of the requested state, so the dashboard
		// and the next boot agree with the running process.
		if actual, ok := m.host.Get(manifest.ID); ok {
			status = actual
		}
	}
	if backup != "" {
		_ = os.RemoveAll(backup)
	}

	m.manifests[manifest.ID] = manifest
	m.dirs[manifest.ID] = destination
	m.state[manifest.ID] = stateEntry{Enabled: status.State == plugins.StateEnabled}
	m.persistLocked()
	extension := extensionFromManifest(manifest, status)
	m.applyIntegrityLocked(&extension, destination)
	return extension, nil
}

// moveAside renames an existing package directory to a dot-prefixed backup so the
// replacement can be rolled back when the new package fails to load.
func (m *Manager) moveAside(destination string) (string, error) {
	if _, err := os.Stat(destination); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", fmt.Errorf("extensions: inspect package directory: %w", err)
	}
	backup, err := os.MkdirTemp(m.root, ".replaced-*")
	if err != nil {
		return "", fmt.Errorf("extensions: prepare package replacement: %w", err)
	}
	// MkdirTemp created the directory; Rename needs the name to be free.
	if err := os.Remove(backup); err != nil {
		return "", fmt.Errorf("extensions: prepare package replacement: %w", err)
	}
	if err := os.Rename(destination, backup); err != nil {
		return "", fmt.Errorf("extensions: set previous package aside: %w", err)
	}
	return backup, nil
}

// readPackage bounds the upload before the zip reader ever sees it.
func readPackage(reader io.Reader, maxBytes int64) ([]byte, error) {
	data, err := safezip.Read(reader, maxBytes)
	if err != nil {
		if errors.Is(err, safezip.ErrTooLarge) {
			return nil, fmt.Errorf("%w: %v", ErrPackageTooLarge, err)
		}
		return nil, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	return data, nil
}

// unpackArchive validates and extracts the archive into destination, then loads
// the manifest so the declared files are checked as a set.
func unpackArchive(archive *zip.Reader, destination string, maxFiles int, maxUnpacked int64) (plugins.Manifest, error) {
	if _, err := safezip.Extract(archive, destination, safezip.Limits{
		MaxFiles:    maxFiles,
		MaxUnpacked: maxUnpacked,
	}); err != nil {
		if errors.Is(err, safezip.ErrTooLarge) {
			return plugins.Manifest{}, fmt.Errorf("%w: %v", ErrPackageTooLarge, err)
		}
		return plugins.Manifest{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}

	manifestPath := filepath.Join(destination, plugins.ManifestFileName)
	info, err := os.Stat(manifestPath)
	if err != nil || !info.Mode().IsRegular() {
		return plugins.Manifest{}, fmt.Errorf(
			"%w: the package root must contain %s", ErrInvalidPackage, plugins.ManifestFileName)
	}
	manifest, err := plugins.LoadManifest(destination)
	if err != nil {
		return plugins.Manifest{}, fmt.Errorf("%w: %v", ErrInvalidPackage, err)
	}
	return manifest, nil
}
