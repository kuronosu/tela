package main

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/kuronosu/tela/cmd/tela/internal/pkgfmt"
)

// The packages of a web app (ADR-365): one zip of what tela build -web
// writes, the site's folder or the server's program.

// The ends of their names, which tela update manifest leaves out.
const (
	webSiteSuffix   = "-js-wasm.zip"
	webServerSuffix = "-server.zip"
)

// packageWeb implements tela package -web.
func packageWeb(goBin string, opts packageOptions, log io.Writer) ([]pkgfmt.Output, error) {
	if len(opts.formats) > 0 || opts.sign || opts.signCmd != nil || opts.msixPublisher != "" || opts.appInstallerURL != "" {
		return nil, errors.New("-web writes a zip: -format, -sign, -sign-cmd and the flags of MSIX are about desktop packages")
	}
	o := opts.build
	if err := checkWebFlags(o); err != nil {
		return nil, err
	}
	t, err := resolveBuildTarget(goBin, o, "package")
	if err != nil {
		return nil, err
	}
	o.simd, o.webTags = t.simd, t.webTags
	src, err := readAppSource(t.pkg, t.deps)
	if err != nil {
		return nil, err
	}

	// The platforms of the server, or none for the site.
	platforms := []string{""}
	if src.Serves && !o.Static.on {
		oses, arches := opts.oses, opts.arches
		if len(oses) == 0 {
			oses = []string{"linux"}
		}
		if len(arches) == 0 {
			arches = []string{"amd64"}
		}
		platforms = nil
		for _, goos := range oses {
			for _, goarch := range arches {
				s := goos + "/" + goarch
				if g, _, err := serverPlatform(s); err != nil || g == "" || goarch == "universal" {
					return nil, fmt.Errorf("-os %s -arch %s: a server is for one platform, such as -os linux -arch arm64", goos, goarch)
				}
				platforms = append(platforms, s)
			}
		}
	} else if len(opts.oses) > 0 || len(opts.arches) > 0 {
		return nil, errors.New("-os and -arch choose the platforms of a web app's server, and this package is a site without one; leave them out")
	}

	title := o.Name
	if title == "" && src.TitleErr == nil {
		title = src.Title
	}
	name := pkgfmt.PackageName(cmp.Or(src.ID, packageBaseName(t.pkg)), title)
	out, err := filepath.Abs(opts.out)
	if err != nil {
		return nil, err
	}

	var outs []pkgfmt.Output
	for _, platform := range platforms {
		path, err := packageWebTarget(goBin, o, t, platform, name, out, log)
		if err != nil {
			return outs, fmt.Errorf("%s: %v", cmp.Or(platform, "the site"), err)
		}
		outs = append(outs, pkgfmt.Output{Path: path})
	}
	return outs, nil
}

// packageWebTarget builds the site, or the server of platform, and zips it
// into out.
func packageWebTarget(goBin string, o buildOptions, t *buildTarget, platform, name, out string, log io.Writer) (string, error) {
	work, err := os.MkdirTemp("", "tela-package-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	folder, program := filepath.Join(work, "out"), ""
	if err := os.Mkdir(folder, 0o755); err != nil {
		return "", err
	}
	o.Out = filepath.Join(folder, "site")
	if platform != "" {
		program = packageBaseName(t.pkg) + "-server"
		if strings.HasPrefix(platform, "windows/") {
			program += ".exe"
		}
		o.Server, o.Out = platform, filepath.Join(folder, program)
	}
	built, err := buildWeb(goBin, o, t, log)
	if err != nil {
		return "", err
	}
	// Only a server's program says what it was built from.
	version, info := strings.TrimPrefix(o.Version, "v"), ""
	if platform != "" {
		info = built
		version = cmp.Or(version, moduleVersionFull(built))
	} else {
		folder = built
		if version == "" {
			fmt.Fprintln(log, "tela package: a site does not say the module's version, so it is 0.0.0; pass -version")
		}
	}
	version = cmp.Or(version, "0.0.0")
	when, _, err := packageTime(info)
	if err != nil {
		return "", err
	}
	suffix := webSiteSuffix
	if platform != "" {
		suffix = "-" + strings.Replace(platform, "/", "-", 1) + webServerSuffix
	}
	return pkgfmt.ZipFolder(out, name+"-"+version+suffix, folder, program, when)
}
