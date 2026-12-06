package kinds

import "testing"

func TestClassifiesProjectFilesAndResources(t *testing.T) {
	kind := New(Overrides{})
	expected := map[string][]string{
		"project": {"build.gradle.kts", "core/build.gradle.kts", "settings.gradle.kts", "gradle/libs.versions.toml",
			"gradle.properties", "build-logic/convention/src/main/kotlin/kmp-lib.gradle.kts",
			"app/src/main/AndroidManifest.xml", "app/proguard-rules.pro", "core/src/nativeInterop/cinterop/x.def",
			"Package.swift", "App.xcodeproj/project.pbxproj", ".github/workflows/ci.yml", ".gitignore",
			"pyproject.toml", "package.json"},
		"resources": {"app/src/main/res/values/strings.xml", "app/src/main/res/drawable/logo.png",
			"core/src/main/resources/rules.tsv", "App/Assets.xcassets/a.imageset/Contents.json",
			"App/en.lproj/Localizable.strings", "App/Main.storyboard", "web/public/logo.svg"},
		"tests": {"core/src/test/resources/vectors.tsv", "app/src/test/AndroidManifest.xml"},
		"code": {"app/src/main/java/com/x/resources/Strings.kt", "app/src/main/java/com/x/ui/layout/Row.kt",
			"README.md", "core/src/commonMain/kotlin/Platform.kt", ""},
	}
	check(t, kind, expected)
}

func TestClassifiesTypicalKotlinPythonAndSwiftLayouts(t *testing.T) {
	kind := New(Overrides{})
	check(t, kind, map[string][]string{
		"project": {
			// Kotlin / Android
			"local.properties", "app/google-services.json", "app/lint-baseline.xml", "app/src/main/baseline-prof.txt",
			"config/scripts/pre-commit",
			// Python
			".pre-commit-config.yaml", "ruff.toml", ".flake8", "mypy.ini", "pytest.ini", "noxfile.py", "MANIFEST.in",
			// Swift / iOS
			"App/Info.plist", "App/GoogleService-Info.plist", "App/PrivacyInfo.xcprivacy", ".xcode-version",
			"ci_scripts/ci_post_clone.sh", "My App.xcodeproj/project.pbxproj"},
		"resources": {
			"pkg/templates/index.html", "pkg/static/app.css", "pkg/data/words.txt",
			"App/Resources/data.json", "App/Preview Content/Preview Assets.xcassets/Contents.json",
			"App/Sounds/ding.caf", "App/Settings.plist"},
		"tests": {"AppUITests/Flow.swift", "AppTests/Helpers.swift", "tests/conftest.py", "pkg/mod_test.py"},
		"code": {"pkg/data/loader.py", "app/src/main/java/com/x/data/Repository.kt", "App/Resources/Theme.swift",
			"pkg/templates/__init__.py", "alembic/versions/1_add.py"},
	})
}

func TestUnicodeWordCharactersCountLikePython(t *testing.T) {
	kind := New(Overrides{})
	check(t, kind, map[string][]string{
		"tests": {"ÄppTests/Flow.swift", "test_ünï.py"},
		"code":  {"src/Ünit.kt"},
	})
}

func TestOverridesWinInOrder(t *testing.T) {
	kind := New(Overrides{Code: []string{"app/src/main/res/raw/rules.js"}, NotTests: []string{"app/src/test/java/com/x/Real.kt"},
		Tests: []string{"*PreviewData.kt"}, Project: []string{"scripts/*"}, Resources: []string{"*.json"}})
	check(t, kind, map[string][]string{
		"code":      {"app/src/main/res/raw/rules.js", "app/src/test/java/com/x/Real.kt"},
		"tests":     {"app/src/main/java/com/x/ActivityCenterPreviewData.kt"},
		"project":   {"scripts/release.sh", "scripts/deep/nested.sh"}, // * crosses slashes, as in fnmatch
		"resources": {"config/flags.json"},
	})
}

func TestFnmatchFollowsPython(t *testing.T) {
	cases := []struct {
		name, pat string
		want      bool
	}{
		{"a/b/c.kt", "a/*.kt", true}, {"Foo.kt", "F?o.kt", true}, {"Foo.kt", "[A-Z]oo.kt", true},
		{"foo.kt", "[!a-z]oo.kt", false}, {"[x", "[x", true}, {"a.b", "a.b", true}, {"axb", "a.b", false},
		{"-", "[a-]", true}, {"b", "[z-a]", false}, {"\\", "[\\]", true}, {"x", "[]x]", true}, {"!", "[!]", false},
		{"a\nb", "a*b", true}, {"[", "[[]", true}, {"^", "[^]", true},
	}
	for _, c := range cases {
		if got := fnmatch(c.name, c.pat); got != c.want {
			t.Errorf("fnmatch(%q, %q) = %v, want %v (re %s)", c.name, c.pat, got, c.want, translate(c.pat))
		}
	}
}

func check(t *testing.T, kind Classifier, expected map[string][]string) {
	t.Helper()
	for k, paths := range expected {
		for _, p := range paths {
			if got := kind(p); got != k {
				t.Errorf("%q: got %s, want %s", p, got, k)
			}
		}
	}
}
