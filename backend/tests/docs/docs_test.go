// Package docs checks what the documents promise and a program can check: the settings, the
// commands, the error codes and the links between them.
package docs

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"app/commands"
	"app/webhooks"
)

const root = "../../.."

var (
	// MD_BROWSE_* is all the ones that start like that.
	setting = regexp.MustCompile(`\bMD_[A-Z0-9_]+\*?`)
	command = regexp.MustCompile("mad-dash:[a-z][a-z-]+")
	read    = regexp.MustCompile(`"(MD_[A-Z0-9_]+)"`)
)

// outside are read by the files that install, develop and measure, and not by the server.
var outside = []string{
	"MD_IMAGE", "MD_VERSION", "MD_HTTP_PORT", "MD_MEMORY", "MD_WORKER_REPLICAS", "MD_INSTALL_DIR",
	"MD_DEMO_IMAGE", "MD_DEMO_PORT", "MD_API_PROXY_TARGET",
	"MD_LAKE_IMAGE", "MD_LAKE_MEMORY", "MD_LAKE_DISK_MB", "MD_LAKE_NETWORK", "MD_RUNNER_IMAGE",
	// The server does not know the key of the bucket: only ../../../lake reads these.
	"MD_LAKE_S3_*", "MD_LAKE_S3_BUCKET", "MD_LAKE_S3_PREFIX", "MD_LAKE_S3_ENDPOINT", "MD_LAKE_S3_REGION", "MD_LAKE_S3_KEY_ID", "MD_LAKE_S3_SECRET", "MD_LAKE_S3_CA", "MD_LAKE_S3_TAKE_FROM",
}

// images have the shape of a command.
var images = []string{"mad-dash:latest", "mad-dash:demo", "mad-dash:ci"}

// history are documents about a day that has passed.
var history = regexp.MustCompile(`-20\d\d-\d\d-\d\d\.md$|/product-`)

func text(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(content)
}

// documents gives the text of each one, by its path from the root.
func documents(t *testing.T) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(root + "/docs/*.md")
	if err != nil || len(paths) < 20 {
		t.Fatal(len(paths), err)
	}
	found := map[string]string{}
	for _, path := range append(paths, root+"/README.md", root+"/CONTRIBUTING.md", root+"/bench/README.md") {
		if !history.MatchString(filepath.ToSlash(path)) {
			name, _ := filepath.Rel(root, path)
			found[name] = text(t, path)
		}
	}

	return found
}

// installers are the files that people install and develop with.
func installers(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{"Dockerfile": text(t, root+"/Dockerfile"), "dev.sh": text(t, root+"/dev.sh"), "backend/.env.example": text(t, "../../.env.example")}
	for _, directory := range []string{"docker", "deploy"} {
		err := filepath.WalkDir(filepath.Join(root, directory), func(path string, entry fs.DirEntry, err error) error {
			// Somebody's own settings are not in the repository.
			if err != nil || entry.IsDir() || strings.HasPrefix(entry.Name(), ".env") && !strings.HasSuffix(entry.Name(), ".example") {
				return err
			}
			name, _ := filepath.Rel(root, path)
			found[name] = text(t, path)

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	return found
}

// known are the settings that the server reads.
func known(t *testing.T) map[string]bool {
	t.Helper()
	found := map[string]bool{}
	err := filepath.WalkDir("../..", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && (entry.Name() == "tests" || entry.Name() == "dbtest") {
			return fs.SkipDir
		}
		if strings.HasSuffix(path, ".go") && !strings.HasSuffix(path, "_test.go") {
			for _, name := range read.FindAllStringSubmatch(text(t, path), -1) {
				found[name[1]] = true
			}
		}

		return nil
	})
	if err != nil || len(found) < 100 {
		t.Fatal(len(found), err)
	}

	return found
}

func TestEverySettingIsDocumented(t *testing.T) {
	documented := map[string]bool{}
	for _, content := range documents(t) {
		for _, name := range setting.FindAllString(content, -1) {
			documented[name] = true
		}
	}
	for _, name := range slices.Sorted(maps.Keys(known(t))) {
		if !documented[name] {
			t.Errorf("the server reads %s, and no document says what it does", name)
		}
	}
}

func TestEverySettingThatIsNamedExists(t *testing.T) {
	read := known(t)
	for _, files := range []map[string]string{documents(t), installers(t)} {
		for path, content := range files {
			for _, name := range setting.FindAllString(content, -1) {
				if !read[name] && !slices.Contains(outside, name) && !strings.HasPrefix(name, "MD_TEST_") && !isFamily(read, name) {
					t.Errorf("%s names %s, which nothing reads", path, name)
				}
			}
		}
	}
}

func isFamily(read map[string]bool, name string) bool {
	start, ok := strings.CutSuffix(name, "*")
	for one := range read {
		if ok && strings.HasPrefix(one, start) {
			return true
		}
	}

	return false
}

func TestTheCommandsThatAreNamedAreTheOnesThatExist(t *testing.T) {
	missing := map[string]bool{}
	for _, one := range commands.All {
		missing[one.Name()] = true
	}
	exists := maps.Clone(missing)
	for path, content := range documents(t) {
		for _, name := range command.FindAllString(content, -1) {
			delete(missing, name)
			if !exists[name] && !slices.Contains(images, name) {
				t.Errorf("%s names the command %s, which does not exist", path, name)
			}
		}
	}
	for name := range missing {
		t.Errorf("no document says when to run %s", name)
	}
}

func TestTheErrorCodesThatAreNamedExist(t *testing.T) {
	codes := map[string]bool{}
	families := map[string]bool{}
	for _, code := range regexp.MustCompile(`= "([a-z_]+)\.([a-z_]+)"`).FindAllStringSubmatch(text(t, "../../api/codes.go"), -1) {
		codes[code[1]+"."+code[2]], families[code[1]] = true, true
	}
	if len(codes) < 50 {
		t.Fatal(len(codes))
	}
	// Names of events and of files.
	others := append([]string{"embed.html", "widget.render"}, webhooks.Events...)
	list := text(t, root+"/docs/api-errors.md")
	for code := range codes {
		if !strings.Contains(list, "`"+code+"`") {
			t.Errorf("docs/api-errors.md does not have %s", code)
		}
	}
	for path, content := range documents(t) {
		for _, named := range regexp.MustCompile("`([a-z_]+)\\.([a-z_]+)`").FindAllStringSubmatch(content, -1) {
			if code := named[1] + "." + named[2]; families[named[1]] && !codes[code] && !slices.Contains(others, code) {
				t.Errorf("%s names the error %s, which does not exist", path, code)
			}
		}
	}
}

func TestTheReadmeHasEveryDocument(t *testing.T) {
	readme := text(t, root+"/README.md")
	for path := range documents(t) {
		if strings.HasPrefix(path, "docs") && !strings.Contains(readme, "("+filepath.ToSlash(path)+")") {
			t.Errorf("the README has no link to %s", path)
		}
	}
}

func TestLinksLeadSomewhere(t *testing.T) {
	link := regexp.MustCompile(`\]\(([^)\s]+)\)`)
	for path, content := range documents(t) {
		for _, found := range link.FindAllStringSubmatch(content, -1) {
			target, anchor, _ := strings.Cut(found[1], "#")
			if strings.Contains(target, "://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			file := filepath.Join(root, path)
			if target != "" {
				file = filepath.Join(root, filepath.Dir(path), target)
			}
			if _, err := os.Stat(file); err != nil {
				t.Errorf("%s: the link %s leads nowhere", path, found[1])
			} else if anchor != "" && strings.HasSuffix(file, ".md") && !slices.Contains(anchors(text(t, file)), anchor) {
				t.Errorf("%s: %s has no section #%s", path, target, anchor)
			}
		}
	}
}

// anchors are the ones that GitHub makes of the titles.
func anchors(content string) []string {
	var found []string
	code := false
	for line := range strings.Lines(content) {
		if strings.HasPrefix(line, "```") {
			code = !code
		}
		title, ok := strings.CutPrefix(strings.TrimLeft(line, "#"), " ")
		if code || !ok || !strings.HasPrefix(line, "#") {
			continue
		}
		title = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`).ReplaceAllString(title, "$1")
		title = regexp.MustCompile(`[^\p{L}\p{N}\p{M} _-]`).ReplaceAllString(strings.ToLower(strings.TrimSpace(title)), "")
		found = append(found, strings.ReplaceAll(title, " ", "-"))
	}

	return found
}

// An agent writes the code of somebody else with this page, and believes what it says.
func TestTheGuideOfTheEmbedNamesWhatExists(t *testing.T) {
	guide, docs := text(t, "../../tools/reference/embed.md"), text(t, "../../../docs/embedding.md")
	routes := text(t, "../../routes/api.go")
	for _, address := range regexp.MustCompile(`/api/v1/[a-z{}/-]+`).FindAllString(guide, -1) {
		if last := address[strings.LastIndex(address, "/"):]; !strings.Contains(routes, last+`"`) {
			t.Errorf("no route ends with %s", last)
		}
	}
	for _, named := range regexp.MustCompile("(?m)^\\| `([a-z]+)`(?:[ ,`a-z]*)\\|").FindAllStringSubmatch(guide, -1) {
		if !strings.Contains(docs, "| `"+named[1]+"` |") {
			t.Errorf("%s is not a field of the token", named[1])
		}
	}
	element := text(t, "../../../frontend/src/element/mad-dash.ts")
	for _, attribute := range []string{"dashboard", "token-url", "mode", "accent", "locale", "filters"} {
		if !strings.Contains(guide, attribute) || !strings.Contains(element, attribute) {
			t.Errorf("the element does not have %s", attribute)
		}
	}
}
