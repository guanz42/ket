package doc

import "testing"

func TestGlob(t *testing.T) {
	for _, tc := range []struct {
		pattern string
		file    string
		want    bool
	}{
		{pattern: "src/**", file: "src", want: true},
		{pattern: "src/**", file: "src/lib/engine.go", want: true},
		{pattern: "src/**", file: "src2/engine.go", want: false},
		{pattern: "**/*_test.go", file: "main_test.go", want: true},
		{pattern: "**/*_test.go", file: "deep/a/main_test.go", want: true},
		{pattern: "src/*.go", file: "src/a/main.go", want: false},
		{pattern: "**/a/**/b", file: "x/a/a/b", want: true},
		{pattern: "**/a/**/b", file: "x/a/b/c", want: false},
		{pattern: "src/[ab]?.go", file: "src/b2.go", want: true},
		{pattern: "**", file: "**", want: true},
		{pattern: "**/*.go", file: "**", want: false},
	} {
		if got := Match(tc.pattern, tc.file); got != tc.want {
			t.Errorf("Match(%q, %q) = %t, want %t", tc.pattern, tc.file, got, tc.want)
		}
	}
	for _, pattern := range []string{"", ".", "/src/*", "../*", "src//file", "src/../**", "src/.Git/**", "src/[abc", "src/\\*"} {
		if err := ValidateGlob(pattern); err == nil {
			t.Errorf("ValidateGlob(%q) accepted invalid glob", pattern)
		}
	}
	ordered := []string{"**", "**/*.go", "src/**", "src/lib/**", "src/lib/engine.go"}
	for i := 1; i < len(ordered); i++ {
		if Specificity(ordered[i]) <= Specificity(ordered[i-1]) {
			t.Errorf("%q should be more specific than %q", ordered[i], ordered[i-1])
		}
	}
}
