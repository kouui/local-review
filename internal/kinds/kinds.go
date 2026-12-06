// Package kinds sorts changed files into code, tests, resources and project files.
package kinds

import (
	"regexp"
	"strings"

	"github.com/kouui/local-review/internal/textutil"
)

// Python's \w and \S are Unicode-aware; Go's are ASCII, so these spell them out.
const (
	w        = `[\p{L}\p{N}_]`
	nonSpace = `[^\t\n\v\f\r \x1c-\x1f\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}]`
)

func re(s string) *regexp.Regexp {
	return regexp.MustCompile(strings.NewReplacer(`\w`, w, `\S`, nonSpace).Replace(s))
}

var (
	// Folders whose contents are tests: common test roots plus Gradle/Android test source sets
	// (src/test, src/androidTest, src/testProdDebug, src/sharedTest, src/testFixtures, ...).
	testDir = re(`^(tests?|__tests__|specs?|e2e|androidTest\w*|sharedTest\w*|testFixtures\w*|test[A-Z]\w*|\w+Tests?)$`)
	// Test file names for languages where tests can sit next to the code they cover.
	testFile = re(`(\w(Tests?|Spec)\.(kt|kts|java|scala|groovy|swift|m|cs)` + // FooTest.kt, FooTests.swift, FooSpec.groovy
		`|^test_.+\.\w+|_test\.(py|go|rb|exs?|dart|c|cc|cpp|rs)|_spec\.rb` + // test_foo.py, foo_test.go, foo_spec.rb
		`|\.(test|spec)\.[cm]?[jt]sx?|^conftest\.py)$`) // foo.test.ts, foo.spec.js

	// Project files: how the code is built, configured, linted and shipped, rather than the code itself.
	projectDir = re(`^(\.github|\.circleci|\.buildkite|\.husky|\.devcontainer|build-logic|buildSrc|gradle|fastlane` +
		`|[^/]+\.xcodeproj|[^/]+\.xcworkspace|xcshareddata|nativeInterop|ci_scripts|scripts|\.githooks)$`)
	projectFile = re(`^(.+\.gradle(\.kts)?|gradle\.properties|gradlew(\.bat)?|gradle-wrapper\.properties|.+\.versions\.toml` +
		`|Package\.swift|Package\.resolved|Podfile(\.lock)?|.+\.podspec|Cartfile(\.resolved)?|Gemfile(\.lock)?|Fastfile|Appfile` +
		`|Makefile|CMakeLists\.txt|Dockerfile|docker-compose.*\.ya?ml|\.gitlab-ci\.yml|Jenkinsfile|Procfile` +
		`|package(-lock)?\.json|yarn\.lock|pnpm-lock\.yaml|tsconfig.*\.json|\.npmrc|\.nvmrc` +
		`|pyproject\.toml|setup\.(py|cfg)|requirements.*\.txt|Pipfile(\.lock)?|poetry\.lock|uv\.lock|tox\.ini|\.python-version` +
		`|\.pre-commit-config\.yaml|\.?ruff\.toml|\.flake8|\.pylintrc|\.coveragerc|mypy\.ini|pytest\.ini|noxfile\.py|MANIFEST\.in` +
		`|go\.(mod|sum)|Cargo\.(toml|lock)|mise\.toml|\.tool-versions|\.xcode-version|local\.properties|google-services\.json` +
		`|(.+-)?Info\.plist|.+\.xcprivacy|baseline-prof\.txt|proguard.*\.txt` +
		`|\.git(ignore|attributes|modules)|\.editorconfig|\.(swiftlint|swiftformat|detekt|ktlint|eslintrc|prettierrc)\S*|detekt.*\.ya?ml|lint(-baseline)?\.xml` +
		`|.+\.(pbxproj|xcscheme|xcconfig|xcworkspacedata|xctestplan|entitlements|pro|def)|AndroidManifest\.xml|stack\.conf)$`)

	// Resources: assets and content the code loads, rather than code.
	resourceDir = re(`(?i)^(res|resources|assets|fonts|images|sounds|media|static|templates|data|locales?|i18n|l10n` +
		`|Preview Content|[^/]+\.xcassets|[^/]+\.lproj)$`)
	// Source code stays code even in a resource folder (a `resources` package, say).
	sourceFile   = re(`\.(kt|kts|java|scala|groovy|swift|mm?|h|c|cc|cpp|go|rs|py|rb|cs|dart)$`)
	resourceFile = re(`(?i)\.(png|jpe?g|gif|webp|svg|ico|heic|pdf|ttf|otf|woff2?|mp3|wav|m4a|caf|aiff?|mp4|mov|lottie|riv` +
		`|strings|stringsdict|xcstrings|xib|storyboard|plist|po|arb)$`)
)

// All lists the kinds in display order.
var All = []string{"code", "tests", "resources", "project"}

// Overrides are per-repo globs (git config local-review.<kind>), matched against the whole path,
// or against the file name when the glob has no "/".
type Overrides struct {
	Code, NotTests, Tests, Project, Resources []string
}

// Classifier returns a file's kind: "code", "tests", "resources" or "project".
type Classifier func(path string) string

// ConfigGetter returns the raw output of `git config --get-all <key>` ("" when unset).
type ConfigGetter func(key string) string

// FromConfig reads overrides from git config.
func FromConfig(get ConfigGetter) Overrides {
	globs := func(key string) []string {
		var out []string
		for _, line := range strings.Split(get("local-review."+key), "\n") {
			out = append(out, textutil.Fields(line)...)
		}
		return out
	}
	return Overrides{Code: globs("code"), NotTests: globs("notTests"), Tests: globs("tests"),
		Project: globs("project"), Resources: globs("resources")}
}

func matches(path string, pats []string) bool {
	name := path[strings.LastIndex(path, "/")+1:]
	for _, p := range pats {
		subject := name
		if strings.Contains(p, "/") {
			subject = path
		}
		if fnmatch(subject, p) {
			return true
		}
	}
	return false
}

// New builds a classifier. Overrides win over the guess, in this order: code, notTests, tests,
// project, resources. notTests only stops a file being a test; it's then guessed as one of the
// others. Tests win over resources and project files among the guesses, so a test's fixtures
// stay with the tests.
func New(over Overrides) Classifier {
	return func(path string) string {
		if path == "" || matches(path, over.Code) {
			return "code"
		}
		notTest := matches(path, over.NotTests)
		if matches(path, over.Tests) && !notTest {
			return "tests"
		}
		if matches(path, over.Project) {
			return "project"
		}
		if matches(path, over.Resources) {
			return "resources"
		}
		parts := strings.Split(path, "/")
		dirs, name := parts[:len(parts)-1], parts[len(parts)-1]
		anyDir := func(re *regexp.Regexp) bool {
			for _, d := range dirs {
				if re.MatchString(d) {
					return true
				}
			}
			return false
		}
		if !notTest && (anyDir(testDir) || testFile.MatchString(name)) {
			return "tests"
		}
		if anyDir(projectDir) || projectFile.MatchString(name) {
			return "project"
		}
		if (anyDir(resourceDir) && !sourceFile.MatchString(name)) || resourceFile.MatchString(name) {
			return "resources"
		}
		return "code"
	}
}
