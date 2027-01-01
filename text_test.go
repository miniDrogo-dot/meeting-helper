package main

import (
	"os"
	"strings"
	"testing"
)

func TestQuestionKind(t *testing.T) {
	names := []string{"Alex", "Alec"}
	for s, want := range map[string]int{
		"The drawings are done.":                           0,
		"It went fine, you know?":                          0,
		"When is the pour scheduled?":                      1,
		"Can you send it by Friday?":                       2,
		"What do you think about the detour":               2,
		"Alec, anything from your side?":                   3,
		"Could you walk us through the results":            2,
		"We looked at Alexander's report.":                 0,
		"so do you have experience with that kind of soil": 2,
	} {
		if got := questionKind(s, names); got != want {
			t.Errorf("%q = %d, want %d", s, got, want)
		}
	}
}

const notes = `# mine
## Testing
关键词：soil, density, lab
- Ran density tests on site
- Six years in the lab
## Software
Keywords: excel, cad
- Excel daily
`

func TestNotes(t *testing.T) {
	c := parseNotes("\ufeff" + strings.ReplaceAll(notes, "\n", "\r\n"))
	if len(c) != 2 || len(c[0].Keys) != 3 || len(c[0].Facts) != 2 {
		t.Fatalf("%+v", c)
	}
	for q, want := range map[string]string{
		"Have you done any soil testing in the lab?": "Testing",
		"Are you comfortable with Excel?":            "Software",
		"How was your weekend?":                      "",
	} {
		got := ""
		if m := matchNotes(c, q); len(m) > 0 {
			got = m[0].Title
		}
		if got != want {
			t.Errorf("%q -> %q, want %q", q, got, want)
		}
	}
	b, _ := webFS.ReadFile("web/notes_template.md")
	if n := len(parseNotes(string(b))); n != 5 {
		t.Errorf("template has %d topics", n)
	}
}

func TestSameWords(t *testing.T) {
	if s := sameWords("send the drawings by friday", "Can you send the drawings by Friday?"); s != 1 {
		t.Error(s)
	}
	if s := sameWords("I will check the drainage", "the budget is fine"); s > 0.3 {
		t.Error(s)
	}
}

// MH_NOTES=file go test -run TestMyNotes -v prints what a personal file finds.
func TestMyNotes(t *testing.T) {
	p := os.Getenv("MH_NOTES")
	if p == "" {
		t.Skip()
	}
	b, _ := os.ReadFile(p)
	c := parseNotes(string(b))
	qs, _ := os.ReadFile(os.Getenv("MH_QUESTIONS"))
	for _, q := range strings.Split(strings.TrimSpace(string(qs)), "\n") {
		t.Logf("%s (kind %d)", q, questionKind(q, nil))
		for _, m := range matchNotes(c, q) {
			t.Logf("    [%s] %s", m.Title, strings.Join(m.Facts, " | "))
		}
	}
}
