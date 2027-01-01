package main

import (
	"regexp"
	"sort"
	"strings"
)

var wordRe = regexp.MustCompile(`[A-Za-z0-9]+(?:['’.][A-Za-z0-9]+)*`)

func words(s string) []string {
	return wordRe.FindAllString(strings.ToLower(strings.ReplaceAll(s, "’", "'")), -1)
}

// sameWords tells how much of a is also in b, so the microphone picking up the
// loudspeaker can be recognised as a repeat.
func sameWords(a, b string) float64 {
	wa := words(a)
	if len(wa) == 0 {
		return 0
	}
	have := map[string]int{}
	for _, w := range words(b) {
		have[w]++
	}
	n := 0
	for _, w := range wa {
		if have[w] > 0 {
			have[w]--
			n++
		}
	}
	return float64(n) / float64(len(wa))
}

var qStart = regexp.MustCompile(`(?i)^(so,? |and |but |ok(ay)?,? |well,? |um,? )*(what|why|how|when|where|who|which|can|could|would|will|do|does|did|is|are|was|were|have|has|had|should|may|any)\b`)
var toYou = regexp.MustCompile(`(?i)\b(you|your|yours|yourself)\b`)
var askYou = regexp.MustCompile(`(?i)(what do you think|your (thoughts|opinion|view|take|side|background|experience)|do you have any|anything (you|from you)|over to you|can you|could you|would you|will you|are you able|have you|tell (me|us) (about|a bit|more|a little)|walk (me|us) through|want to add|like to add|how about you|what about you)`)
var thanksEnd = regexp.MustCompile(`(?i)(you know\?|right\?|okay\?|ok\?|yeah\?|see\?)\s*$`)

// questionKind: 0 none, 1 a question, 2 probably put to him, 3 his name was said.
func questionKind(t string, names []string) int {
	t = strings.TrimSpace(t)
	low := strings.ToLower(t)
	q := strings.Contains(t, "?") && !thanksEnd.MatchString(t)
	if !q {
		for _, s := range regexp.MustCompile(`[.!?]+\s*`).Split(t, -1) {
			if len(words(s)) >= 4 && qStart.MatchString(s) && toYou.MatchString(s) {
				q = true
			}
		}
	}
	named := false
	for _, n := range names {
		n = strings.ToLower(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if regexp.MustCompile(`(^|[^\p{L}])` + regexp.QuoteMeta(n) + `($|[^\p{L}])`).MatchString(low) {
			named = true
		}
	}
	switch {
	case named:
		return 3
	case askYou.MatchString(t):
		return 2
	case q && toYou.MatchString(t):
		return 2
	case q:
		return 1
	}
	return 0
}

// Card is one topic of the personal notes: a title, words that point to it,
// and a few short facts.
type Card struct {
	Title string   `json:"title"`
	Keys  []string `json:"keys"`
	Facts []string `json:"facts"`
}

// parseNotes reads the notes file:
//
//	## Title
//	关键词: word, word
//	- fact
func parseNotes(s string) []Card {
	var out []Card
	var c *Card
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
		switch {
		case strings.HasPrefix(l, "## "):
			out = append(out, Card{Title: strings.TrimSpace(l[3:])})
			c = &out[len(out)-1]
		case c == nil || l == "" || strings.HasPrefix(l, "#"):
		case strings.HasPrefix(l, "关键词") || strings.HasPrefix(strings.ToLower(l), "keywords"):
			if i := strings.IndexAny(l, ":："); i >= 0 {
				rest := strings.TrimLeft(l[i:], ":： ")
				for _, k := range strings.FieldsFunc(rest, func(r rune) bool { return strings.ContainsRune(",，、;；", r) }) {
					if k = strings.TrimSpace(k); k != "" {
						c.Keys = append(c.Keys, strings.ToLower(k))
					}
				}
			}
		case strings.HasPrefix(l, "- "), strings.HasPrefix(l, "* "), strings.HasPrefix(l, "•"):
			if strings.Contains(l, "请确认") { // not sure yet, so it is not shown in a meeting
				continue
			}
			c.Facts = append(c.Facts, strings.TrimSpace(strings.TrimLeft(l, "-*• ")))
		}
	}
	return out
}

var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields("a an the and or but so to of in on at for with from by as is are was were be been do does did have has had i you he she it we they me us your our my this that these those what which who when where why how can could would will should may any some about tell more bit little there here just like not no yes if than then them his her its much many very also into over know think want get got go going one use used using work worked working") {
		stop[w] = true
	}
}

func stem(w string) string {
	for _, s := range []string{"ications", "ication", "ings", "ing", "ies", "ed", "es", "s"} {
		if len(w) > len(s)+3 && strings.HasSuffix(w, s) {
			return w[:len(w)-len(s)]
		}
	}
	return w
}

// matchNotes finds the topics a question is about. It only looks things up in
// the person's own notes; it does not write an answer.
func matchNotes(cards []Card, text string) []Card {
	low := " " + strings.Join(words(text), " ") + " "
	in := map[string]bool{}
	for _, w := range words(text) {
		if !stop[w] {
			in[stem(w)] = true
		}
	}
	type hit struct {
		c Card
		s float64
	}
	var hits []hit
	for _, c := range cards {
		if len(c.Facts) == 0 {
			continue
		}
		s := 0.0
		for _, k := range c.Keys {
			kw := strings.Join(words(k), " ")
			if kw == "" {
				continue
			}
			if strings.Contains(low, " "+kw+" ") {
				s += 2 + float64(strings.Count(kw, " "))*1.5
			} else if !strings.Contains(kw, " ") && !stop[kw] && in[stem(kw)] {
				s += 2
			}
		}
		rank := map[int]int{}
		seen := map[string]bool{}
		for i, f := range c.Facts {
			for _, w := range words(f) {
				if stop[w] || len(w) < 3 {
					continue
				}
				if in[stem(w)] {
					rank[i]++
					if !seen[stem(w)] {
						seen[stem(w)] = true
						s += 0.6
					}
				}
			}
		}
		if s < 2 {
			continue
		}
		idx := make([]int, len(c.Facts))
		for i := range idx {
			idx[i] = i
		}
		sort.SliceStable(idx, func(a, b int) bool { return rank[idx[a]] > rank[idx[b]] })
		if len(idx) > 5 {
			idx = idx[:5]
		}
		sort.Ints(idx)
		n := Card{Title: c.Title}
		for _, i := range idx {
			n.Facts = append(n.Facts, c.Facts[i])
		}
		hits = append(hits, hit{n, s})
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].s > hits[b].s })
	var out []Card
	for i, h := range hits {
		if i == 2 || h.s < hits[0].s*0.6 {
			break
		}
		out = append(out, h.c)
	}
	return out
}
