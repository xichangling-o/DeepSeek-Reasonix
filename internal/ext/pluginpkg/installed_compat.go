package pluginpkg

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"reasonix/internal/base/textutil"
)

func migratedWarning(name string) string {
	return fmt.Sprintf("%s: automatically migrated managed manifest to %s (backup: %s.bak)", textutil.ShownIdentity(name), ManifestAPIVersionV2, NativeManifest)
}

func migrateRemediation(name string) string {
	return fmt.Sprintf("reasonix plugin migrate %s --to-v2", textutil.ShownIdentity(name))
}

// incompatibleWarning writes the whole sentence first and shows the error as a
// literal: its text can come from the package's own manifest.
func incompatibleWarning(name string, err error, remediation string) string {
	return fmt.Sprintf("%s: %s: %s; remediation: %s", textutil.ShownIdentity(name), PluginStatusDisabledIncompatible, textutil.ShownLocator(err.Error()), remediation)
}

// installedCache remembers the last LoadInstalled answer behind the signature
// of what a scan reads: the state file and the plugins directory. An install,
// removal or enablement rewrite rewrites the state file, which is what moves
// the signature, so a hot path that loads config many times a second reads a
// snapshot, not a re-parse. A failed read is never cached; the slice is shared.
var installedCache struct {
	mu       sync.Mutex
	sig      string
	packages []InstalledPackage
	warnings []string
}

// installedSignature stats the two places a scan reads.
func installedSignature(reasonixHome string) string {
	var b strings.Builder
	for _, p := range []string{StatePath(reasonixHome), PluginsDir(reasonixHome)} {
		if info, err := os.Stat(p); err != nil {
			b.WriteString(p + ":missing;")
		} else {
			fmt.Fprintf(&b, "%s:%d:%d;", p, info.ModTime().UnixNano(), info.Size())
		}
	}
	return b.String()
}

// LoadInstalled reads one snapshot of the state file and parses the enabled
// packages from it with no lock held, so a slow disk stalls only this caller.
// The result describes the snapshot: an install that lands mid-parse shows up
// in the next call, exactly as if this call had finished first.
func LoadInstalled(reasonixHome string) ([]InstalledPackage, []string) {
	sig := installedSignature(reasonixHome)
	stateMu.Lock()
	if installedCache.sig == sig && installedCache.packages != nil {
		packages, warnings := installedCache.packages, installedCache.warnings
		stateMu.Unlock()
		return packages, warnings
	}
	stateMu.Unlock()

	out, warnings := loadInstalledScan(reasonixHome)

	stateMu.Lock()
	if len(warnings) == 0 || !stateReadFailed(warnings) {
		installedCache.sig, installedCache.packages, installedCache.warnings = sig, out, warnings
	}
	stateMu.Unlock()
	return out, warnings
}

// stateReadFailed reports the one warning shape a failed state read produces,
// which must not be cached: the next call would stick to an empty catalog
// until something else moved the signature.
func stateReadFailed(warnings []string) bool {
	return len(warnings) == 1 && strings.Contains(warnings[0], StateFilename)
}

func loadInstalledScan(reasonixHome string) ([]InstalledPackage, []string) {
	st, err := LoadState(reasonixHome)
	if err != nil {
		return nil, []string{err.Error()}
	}
	var out []InstalledPackage
	var warnings []string
	var verdicts []statusVerdict
	for _, installed := range st.Plugins {
		if !installed.Enabled {
			continue
		}
		root := ResolveRoot(reasonixHome, installed.Root)
		pkg, pkgWarnings, err := ParseDir(root)
		if err != nil && errors.Is(err, ErrMissingAPIVersion) && managedPluginRoot(reasonixHome, installed, root) {
			var migrated bool
			pkg, pkgWarnings, migrated, err = migrateManagedManifest(root)
			if migrated {
				warnings = append(warnings, migratedWarning(installed.Name))
			}
		}
		if err != nil {
			reason := err.Error()
			if installed.Status != PluginStatusDisabledIncompatible || installed.StatusReason != reason {
				verdicts = append(verdicts, statusVerdict{installed: installed, status: PluginStatusDisabledIncompatible, reason: reason})
			}
			remediation := "repair or reinstall the plugin"
			if errors.Is(err, ErrMissingAPIVersion) {
				remediation = migrateRemediation(installed.Name)
			}
			warnings = append(warnings, incompatibleWarning(installed.Name, err, remediation))
			continue
		}
		if installed.Status != "" || installed.StatusReason != "" {
			verdicts = append(verdicts, statusVerdict{installed: installed})
		}
		out = append(out, InstalledPackage{Installed: installed, Package: pkg, Warnings: pkgWarnings})
	}
	if err := persistStatusVerdicts(reasonixHome, verdicts); err != nil {
		warnings = append(warnings, "persist plugin compatibility status: "+textutil.ShownLocator(err.Error()))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Installed.Name < out[j].Installed.Name })
	return out, warnings
}

// migrateLock keeps two loaders from rewriting the same manifest at once; the
// loser re-parses and finds the winner's result.
var migrateLock sync.Mutex

func migrateManagedManifest(root string) (Package, []string, bool, error) {
	migrateLock.Lock()
	defer migrateLock.Unlock()
	if pkg, warnings, err := ParseDir(root); !errors.Is(err, ErrMissingAPIVersion) {
		return pkg, warnings, false, err
	}
	legacy, _, migrateErr := ParseNativeForMigrate(root)
	if migrateErr == nil {
		var data []byte
		data, migrateErr = MigrateManifestToV2(legacy)
		if migrateErr == nil {
			migrateErr = WriteMigratedManifestV2(root, data)
		}
	}
	if migrateErr != nil {
		return Package{}, nil, false, fmt.Errorf("automatic managed-plugin migration failed: %w", migrateErr)
	}
	pkg, warnings, err := ParseDir(root)
	return pkg, warnings, err == nil, err
}

// statusVerdict is a compatibility status computed against a snapshot entry.
type statusVerdict struct {
	installed      InstalledPlugin
	status, reason string
}

// persistStatusVerdicts applies verdicts to the current state, skipping any
// entry that was removed, reinstalled or disabled since the snapshot: a verdict
// about an install that is no longer the entry says nothing about it.
func persistStatusVerdicts(reasonixHome string, verdicts []statusVerdict) error {
	if len(verdicts) == 0 {
		return nil
	}
	stateMu.Lock()
	defer stateMu.Unlock()
	st, err := LoadState(reasonixHome)
	if err != nil {
		return err
	}
	changed := false
	for _, v := range verdicts {
		for i := range st.Plugins {
			cur := &st.Plugins[i]
			if cur.Name != v.installed.Name || !cur.Enabled || cur.Root != v.installed.Root || cur.Generation != v.installed.Generation {
				continue
			}
			if cur.Status != v.status || cur.StatusReason != v.reason {
				cur.Status, cur.StatusReason = v.status, v.reason
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	return SaveState(reasonixHome, st)
}

func managedPluginRoot(reasonixHome string, installed InstalledPlugin, root string) bool {
	if filepath.IsAbs(strings.TrimSpace(installed.Root)) {
		return false
	}
	managed := filepath.Clean(PluginsDir(reasonixHome))
	rel, err := filepath.Rel(managed, filepath.Clean(root))
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	current := managed
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	info, err := os.Lstat(filepath.Join(root, NativeManifest))
	return err == nil && info.Mode()&os.ModeSymlink == 0
}
