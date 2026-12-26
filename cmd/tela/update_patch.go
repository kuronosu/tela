package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/kuronosu/tela/internal/delta"
	"github.com/kuronosu/tela/update"
)

// makePatches writes, next to the artifact a of the release version, in file,
// patches from the artifacts for the same target of the n newest releases before
// it, whose files it looks for by the names of their URLs in file's folder, and
// in that of the manifest. It returns them, and what it did, a line for each
// release. A patch has to be less than half the artifact, or clients do not take
// it.
func makePatches(file string, a update.Artifact, version, baseURL string, releases []update.Release, n int, manifest string) (patches []update.Patch, lines []string, err error) {
	if !slices.Contains([]string{"appimage", "app", "zip"}, a.Format) {
		return nil, nil, nil // a package manager updates it
	}
	var olds []update.Release
	for _, r := range releases {
		if c, err := update.CompareVersions(r.Version, version); err == nil && c < 0 {
			olds = append(olds, r)
		}
	}
	slices.SortStableFunc(olds, func(a, b update.Release) int {
		c, _ := update.CompareVersions(b.Version, a.Version) // both compared above
		return c
	})
	var data []byte
	for _, r := range olds[:min(n, len(olds))] {
		i := slices.IndexFunc(r.Artifacts, func(o update.Artifact) bool {
			return o.OS == a.OS && o.Arch == a.Arch && o.Format == a.Format
		})
		if i < 0 {
			continue
		}
		from := r.Artifacts[i]
		none := func(format string, args ...any) {
			lines = append(lines, fmt.Sprintf("no patch from %s for %s: ", r.Version, filepath.Base(file))+fmt.Sprintf(format, args...))
		}
		old := findArtifact(from, filepath.Dir(file), filepath.Dir(manifest))
		if old == nil {
			none("its file, %s, is not in the folder", artifactName(from))
			continue
		}
		if data == nil {
			if data, err = os.ReadFile(file); err != nil {
				return nil, nil, err
			}
		}
		patch, err := delta.Make(old, data, a.Format != "appimage")
		if err != nil {
			none("%v", err)
			continue
		}
		if int64(len(patch)) >= a.Size/2 {
			none("it would be %s of %s", byteSize(int64(len(patch))), byteSize(a.Size))
			continue
		}
		name := filepath.Base(file) + ".from-" + r.Version + ".patch"
		if err := os.WriteFile(filepath.Join(filepath.Dir(file), name), patch, 0o644); err != nil {
			return nil, nil, err
		}
		u, err := artifactURL(name, baseURL)
		if err != nil {
			return nil, nil, err
		}
		sum := sha256.Sum256(patch)
		patches = append(patches, update.Patch{From: r.Version, FromSHA256: from.SHA256, Kind: delta.Kind, URL: u, Size: int64(len(patch)), SHA256: hex.EncodeToString(sum[:])})
		lines = append(lines, fmt.Sprintf("wrote %s: %s of %s", filepath.Join(filepath.Dir(file), name), byteSize(int64(len(patch))), byteSize(a.Size)))
	}
	return patches, lines, nil
}

// artifactName returns the file name at the end of an artifact's URL.
func artifactName(a update.Artifact) string {
	u, err := url.Parse(a.URL)
	if err != nil {
		return ""
	}
	return path.Base(u.Path)
}

// findArtifact returns the content of the file of a in one of dirs, nil when
// there is none with its hash.
func findArtifact(a update.Artifact, dirs ...string) []byte {
	name := artifactName(a)
	if !filepath.IsLocal(name) {
		return nil
	}
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		if sum := sha256.Sum256(data); strings.EqualFold(hex.EncodeToString(sum[:]), a.SHA256) {
			return data
		}
	}
	return nil
}
