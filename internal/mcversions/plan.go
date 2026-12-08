package mcversions

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Action kinds, each one Wings call.
const (
	ActPull       = "pull"
	ActDecompress = "decompress"
	ActDelete     = "delete"
	ActRename     = "rename"
)

// Action is one file operation run through Wings, with paths relative to
// the server's root.
type Action struct {
	Kind string
	// Root is the directory the action works in ("/" is the server root).
	Root string
	// File is the file name inside Root (the target for pull and rename's
	// source).
	File string
	URL  string
	// To is rename's new name inside Root.
	To string
	// Optional actions may fail, for example deleting a file that is not
	// there.
	Optional bool
}

// catalogJar is the jar name the MCJars install steps produce.
const catalogJar = "server.jar"

// cleanRel checks that p is a relative path inside the server folder and
// returns it as an absolute path from the server root ("/x/y").
func cleanRel(p string) (string, error) {
	if p == "" || strings.Contains(p, "\\") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") {
		return "", fmt.Errorf("unsafe path %q", p)
	}
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return "", fmt.Errorf("unsafe path %q", p)
		}
	}
	return path.Clean("/" + p), nil
}

// CleanJarFile checks a SERVER_JARFILE value.
func CleanJarFile(p string) (string, error) {
	p = strings.TrimSpace(p)
	c, err := cleanRel(p)
	if err != nil || c == "/" {
		return "", fmt.Errorf("unsafe jar file %q", p)
	}
	return strings.TrimPrefix(c, "/"), nil
}

func split(abs string) (dir, file string) {
	return path.Dir(abs), path.Base(abs)
}

// Plan turns a build's install steps into Wings actions. jarFile is the
// server's SERVER_JARFILE; the build is installed as server.jar and moved
// there when it differs. Every URL and path is checked before anything
// runs, so a bad catalog answer cannot touch files outside the server.
func Plan(b Build, loader Loader, jarFile string) ([]Action, error) {
	jar, err := CleanJarFile(jarFile)
	if err != nil {
		return nil, err
	}
	var out []Action
	// Forge's start command in the Pterodactyl egg prefers @unix_args.txt
	// when it exists, which would keep starting Forge after a switch away.
	if loader.ID != "FORGE" && loader.ID != "NEOFORGE" {
		out = append(out, Action{Kind: ActDelete, Root: "/", File: "unix_args.txt", Optional: true})
	}
	steps := 0
	for _, group := range b.Installation {
		for _, s := range group {
			steps++
			switch s.Type {
			case "download":
				u, err := url.Parse(s.URL)
				if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
					return nil, fmt.Errorf("unsafe download URL %q", s.URL)
				}
				abs, err := cleanRel(s.File)
				if err != nil || abs == "/" {
					return nil, fmt.Errorf("unsafe download target %q", s.File)
				}
				dir, file := split(abs)
				out = append(out, Action{Kind: ActPull, Root: dir, File: file, URL: s.URL})
			case "remove":
				abs, err := cleanRel(s.Location)
				if err != nil || abs == "/" {
					return nil, fmt.Errorf("unsafe remove target %q", s.Location)
				}
				dir, file := split(abs)
				out = append(out, Action{Kind: ActDelete, Root: dir, File: file, Optional: true})
			case "unzip":
				loc, err := cleanRel(s.Location)
				if err != nil {
					return nil, err
				}
				file, err := cleanRel(s.File)
				if err != nil {
					return nil, err
				}
				// Wings looks for the archive inside the folder it extracts to.
				rel := ""
				switch {
				case loc == "/":
					rel = strings.TrimPrefix(file, "/")
				case strings.HasPrefix(file, loc+"/"):
					rel = file[len(loc)+1:]
				}
				if rel == "" {
					return nil, fmt.Errorf("archive %q is outside %q", s.File, s.Location)
				}
				out = append(out, Action{Kind: ActDecompress, Root: loc, File: rel})
			default:
				return nil, fmt.Errorf("unknown install step %q", s.Type)
			}
		}
	}
	if steps == 0 {
		return nil, fmt.Errorf("the build has no install steps")
	}
	if jar != catalogJar {
		dir, file := split("/" + jar)
		if dir == "/" {
			out = append(out,
				Action{Kind: ActDelete, Root: "/", File: file, Optional: true},
				Action{Kind: ActRename, Root: "/", File: catalogJar, To: file},
			)
		} else {
			// Wings renames within one root, so give the full path.
			out = append(out,
				Action{Kind: ActDelete, Root: dir, File: file, Optional: true},
				Action{Kind: ActRename, Root: "/", File: catalogJar, To: jar},
			)
		}
	}
	return out, nil
}

var javaRe = regexp.MustCompile(`(?i)java[^0-9a-z]{0,3}(\d{1,2})\b`)

// JavaOf reads the Java version from an image name or label, or 0.
func JavaOf(s string) int {
	m := javaRe.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(m[1])
	return n
}

// Image is one of an egg's Docker images.
type Image struct {
	Label string
	Image string
}

func imageJava(i Image) int {
	if n := JavaOf(i.Image); n > 0 {
		return n
	}
	return JavaOf(i.Label)
}

// PickImage chooses the image to run a version that needs Java want. It
// returns "" to keep the current image, and ok=false when no image of the
// egg can run it and the current one is too old.
func PickImage(images []Image, current string, want int) (image string, ok bool) {
	if want <= 0 {
		return "", true
	}
	cur := JavaOf(current)
	for _, i := range images {
		if i.Image == current {
			cur = imageJava(i)
		}
	}
	if cur == want {
		return "", true
	}
	for _, i := range images {
		if imageJava(i) == want {
			return i.Image, true
		}
	}
	if cur > want {
		return "", true
	}
	// The smallest newer Java the egg offers.
	sorted := append([]Image(nil), images...)
	sort.SliceStable(sorted, func(a, b int) bool { return imageJava(sorted[a]) < imageJava(sorted[b]) })
	for _, i := range sorted {
		if imageJava(i) > want {
			return i.Image, true
		}
	}
	return "", false
}
