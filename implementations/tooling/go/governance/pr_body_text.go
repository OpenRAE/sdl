package governance

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
)

func prStripIgnored(text string) string {
	text = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(text, "")
	marker := regexp.MustCompile("^[ \\t]*(`{3,}|~{3,})")
	kept := []string{}
	var fence byte
	width := 0
	for _, line := range pythonLines(text, false) {
		match := marker.FindStringSubmatch(line)
		if fence == 0 {
			if match == nil {
				kept = append(kept, line)
			} else {
				fence, width = match[1][0], len(match[1])
			}
			continue
		}
		if match != nil && match[1][0] == fence && len(match[1]) >= width {
			fence = 0
		}
	}
	return strings.Join(kept, "\n")
}

func prHeading(line string) string {
	if len(line) < 3 || !strings.HasPrefix(line, "##") || line[2] != ' ' && line[2] != '\t' {
		return ""
	}
	return cases.Fold().String(strings.TrimFunc(line[3:], pythonWhitespace))
}

func prSections(text string) map[string][]string {
	sections := map[string][]string{}
	current := ""
	lines := []string{}
	for _, line := range pythonLines(text, false) {
		name := prHeading(line)
		if name == "" {
			lines = append(lines, line)
			continue
		}
		if current != "" {
			sections[current] = append(sections[current], strings.TrimFunc(strings.Join(lines, "\n"), pythonWhitespace))
		}
		current, lines = name, nil
	}
	if current != "" {
		sections[current] = append(sections[current], strings.TrimFunc(strings.Join(lines, "\n"), pythonWhitespace))
	}
	return sections
}

// prContent holds each summary and each block of test notes in a body.
type prContent struct{ summary, verification []string }

// prReadContent reads the Summary and Test Plan sections of a sectioned body.
// Any other body has the plain layout that Ground Control renders: a summary
// paragraph, a list of changes, and test notes.
func prReadContent(body string) prContent {
	sections := prSections(body)
	first, _, _ := strings.Cut(strings.TrimLeftFunc(body, pythonWhitespace), "\n")
	if len(sections[prSummarySection]) > 0 || prHeading(first) != "" {
		return prContent{sections[prSummarySection], sections[prVerificationSection]}
	}
	summary, notes := prPlainContent(prParagraphs(body))
	return prContent{[]string{summary}, []string{notes}}
}

// prPlainContent excludes the first list after the summary from the notes,
// because that list describes the changes.
func prPlainContent(paragraphs []string) (string, string) {
	if len(paragraphs) == 0 {
		return "", ""
	}
	notes := slices.Clone(paragraphs[1:])
	changes := slices.IndexFunc(notes, regexp.MustCompile(`^[-*+][ \t]`).MatchString)
	if changes >= 0 {
		notes = slices.Delete(notes, changes, changes+1)
	}
	return paragraphs[0], strings.Join(notes, "\n")
}

// prParagraphs splits text at blank lines, headings and issue declarations,
// and omits those lines.
func prParagraphs(body string) []string {
	heading := regexp.MustCompile(`^#{1,6}[ \t]`)
	paragraphs := []string{}
	open := false
	for _, line := range pythonLines(body, false) {
		switch {
		case strings.TrimFunc(line, pythonWhitespace) == "" || heading.MatchString(line) || prDeclaration(line):
			open = false
		case open:
			paragraphs[len(paragraphs)-1] += "\n" + line
		default:
			paragraphs = append(paragraphs, line)
			open = true
		}
	}
	return paragraphs
}

func prVerified(notes string) bool {
	notes = regexp.MustCompile(`(?m)^[ \t]*[-*+][ \t]+\[[ xX]\].*$`).ReplaceAllString(notes, "")
	notes = strings.TrimFunc(notes, pythonWhitespace)
	return prMeaningful(notes, 2) && prEvidence(notes)
}

func prDeclaration(line string) bool {
	return len(prIssueNumbers(line, "Closes")) > 0 || len(prIssueNumbers(line, "Refs")) > 0 || len(prNoIssueReasons(line)) > 0
}

func prMeaningful(text string, minimumWords int) bool {
	// Fixed phrases include dotted and dotless I from the reference's
	// case-insensitive spelling.
	placeholder := regexp.MustCompile(`(?i)(?:todo|tbd|placeholder|n/?a)|br[iİı]ef descr[iİı]pt[iİı]on|add (?:context|deta[iİı]ls)|descr[iİı]be (?:the )?(?:problem|f[iİı]x|ver[iİı]f[iİı]cat[iİı]on)|#(?:xx|n)`)
	var out strings.Builder
	previous := 0
	for offset := 0; offset < len(text); {
		bounds := placeholder.FindStringIndex(text[offset:])
		if bounds == nil {
			break
		}
		start, end := bounds[0]+offset, bounds[1]+offset
		if !prPlaceholder(text, start, end) {
			offset = start + 1
			continue
		}
		out.WriteString(text[previous:start])
		out.WriteByte(' ')
		previous, offset = end, end
	}
	out.WriteString(text[previous:])
	remaining := strings.NewReplacer("*", "", "_", "", "`", "", "#", "").Replace(out.String())
	remaining = strings.TrimFunc(remaining, pythonWhitespace)
	words := regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9'/-]*`).FindAllStringIndex(remaining, -1)
	return pythonStringLength(remaining) >= 12 && len(words) >= minimumWords
}

func prPlaceholder(text string, start, end int) bool {
	match := text[start:end]
	if strings.HasPrefix(match, "#") {
		return !prWordAfter(text, end)
	}
	return strings.ContainsRune(match, ' ') || prWordBounds(text, start, end)
}

func prEvidence(text string) bool {
	if regexp.MustCompile("`[^`]+`").MatchString(text) {
		return true
	}
	hint := regexp.MustCompile(`(?i)(?:pass(?:ed|es)?|test(?:ed|s)?|ver[iİı]fy|ver[iİı]f[iİı]ed|ver[iİı]f[iİı]cat[iİı]on|nox|pytest|ruff|mypy|manual(?:ly)?|not run|not appl[iİı]cable|bu[iİı]ld|smoke)`)
	for _, bounds := range hint.FindAllStringIndex(text, -1) {
		if prWordBounds(text, bounds[0], bounds[1]) {
			return true
		}
	}
	return false
}

func prWordBounds(text string, start, end int) bool {
	if start > 0 {
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		if prWordRune(before) {
			return false
		}
	}
	return !prWordAfter(text, end)
}

func prWordAfter(text string, end int) bool {
	if end == len(text) {
		return false
	}
	after, _ := utf8.DecodeRuneInString(text[end:])
	return prWordRune(after)
}

func prWordRune(value rune) bool {
	return value == '_' || unicode.IsLetter(value) || unicode.IsNumber(value)
}

func prClosingPattern() *regexp.Regexp {
	repository := `[A-Za-z0-9_.İı-]+/[A-Za-z0-9_.İı-]+`
	return regexp.MustCompile(`(?i)(?:close[sd]?|f[iİı]x(?:e[sd])?|resolve[sd]?)(?::[ \t]*|[ \t]+)(?:#\p{Nd}+|(` + repository + `)#\p{Nd}+|https?://g[iİı]thub\.com/(` + repository + `)/[iİı]ssues/\p{Nd}+)`)
}

func prClosingReferences(text, repository string, pattern *regexp.Regexp) []string {
	result := []string{}
	for _, match := range pattern.FindAllStringSubmatchIndex(text, -1) {
		if !prWordBounds(text, match[0], match[1]) {
			continue
		}
		selected := ""
		for _, group := range []int{2, 4} {
			if match[group] >= 0 {
				selected = text[match[group]:match[group+1]]
			}
		}
		if selected != "" && !prRepositoryEqual(selected, repository) {
			continue
		}
		result = append(result, text[match[0]:match[1]])
	}
	return result
}

func prRepositoryEqual(actual, expected string) bool {
	actual = strings.Map(func(r rune) rune {
		if r == 'İ' || r == 'ı' {
			return 'i'
		}
		return r
	}, actual)
	return strings.EqualFold(actual, expected)
}
