package main

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
)

var versionHeadingRe = regexp.MustCompile(`^\[?v?\d+(\.\d+)+`)

func isVersionHeading(title string) bool {
	t := strings.TrimSpace(title)
	if strings.EqualFold(t, "unreleased") {
		return true
	}
	return versionHeadingRe.MatchString(strings.ToLower(t))
}

// excerptRunes 截取前 max 个字符，并提示已截断。
func excerptRunes(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "\n\n…（资料较长，已截断）"
}

func sourceChunks(source string) []string {
	source = strings.TrimSpace(source)
	if source == "" {
		return nil
	}
	var chunks []string
	var cur strings.Builder
	flush := func() {
		text := strings.TrimSpace(cur.String())
		if text != "" {
			chunks = append(chunks, text)
		}
		cur.Reset()
	}
	inFence := false
	for _, line := range strings.Split(source, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(t, "#") && cur.Len() > 0 {
			flush()
		}
		cur.WriteString(line)
		cur.WriteByte('\n')
		if cur.Len() >= 1600 {
			flush()
		}
	}
	flush()
	return chunks
}

// queryTerms 生成用于检索的中英文关键词：英文单词 + 中文 2/3 字片段。
func queryTerms(query string) []string {
	seen := map[string]bool{}
	terms := []string{}
	add := func(s string) {
		s = strings.TrimSpace(strings.ToLower(s))
		if s == "" || seen[s] {
			return
		}
		seen[s] = true
		terms = append(terms, s)
	}
	var han, word []rune
	flushHan := func() {
		if len(han) == 0 {
			return
		}
		for i := 0; i < len(han)-1; i++ {
			add(string(han[i : i+2]))
		}
		for i := 0; i < len(han)-2; i++ {
			add(string(han[i : i+3]))
		}
		han = nil
	}
	flushWord := func() {
		if len(word) >= 2 {
			add(string(word))
		}
		word = nil
	}
	for _, r := range query {
		switch {
		case unicode.Is(unicode.Han, r):
			flushWord()
			han = append(han, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '+' || r == '#' || r == '.':
			flushHan()
			word = append(word, r)
		default:
			flushHan()
			flushWord()
		}
	}
	flushHan()
	flushWord()
	if len(terms) > 240 {
		terms = terms[:240]
	}
	return terms
}

// retrieveSource 从资料中挑选与课时最相关的片段；资料不超长时直接返回全文。
func retrieveSource(source, query string, maxRunes int) string {
	source = strings.TrimSpace(source)
	if source == "" || maxRunes <= 0 {
		return ""
	}
	if len([]rune(source)) <= maxRunes {
		return source
	}
	chunks := sourceChunks(source)
	terms := queryTerms(query)
	type scored struct {
		idx   int
		score int
	}
	list := make([]scored, 0, len(chunks))
	for i, c := range chunks {
		lower := strings.ToLower(c)
		score := 0
		for _, t := range terms {
			if strings.Contains(lower, t) {
				score += len([]rune(t))
			}
		}
		list = append(list, scored{idx: i, score: score})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score == list[j].score {
			return list[i].idx < list[j].idx
		}
		return list[i].score > list[j].score
	})
	if len(list) == 0 || list[0].score == 0 {
		return excerptRunes(source, maxRunes)
	}
	selected := []int{}
	used := 0
	for _, item := range list {
		if item.score <= 0 {
			break
		}
		n := len([]rune(chunks[item.idx]))
		if used+n > maxRunes && len(selected) > 0 {
			continue
		}
		selected = append(selected, item.idx)
		used += n
		if used >= maxRunes {
			break
		}
	}
	sort.Ints(selected)
	var sb strings.Builder
	for i, idx := range selected {
		if i > 0 {
			sb.WriteString("\n\n…\n\n")
		}
		sb.WriteString(chunks[idx])
	}
	out := strings.TrimSpace(sb.String())
	if out == "" {
		return excerptRunes(source, maxRunes)
	}
	return excerptRunes(out, maxRunes)
}

// sourceHeadingList 提取资料中的章节标题，帮助模型把握长文档的结构。
func sourceHeadingList(source string, limit int) string {
	if limit <= 0 {
		limit = 100
	}
	seen := map[string]bool{}
	out := []string{}
	inFence := false
	for _, line := range strings.Split(source, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		level := 0
		for level < len(t) && level < 4 && t[level] == '#' {
			level++
		}
		if level < 1 || level > 3 {
			continue
		}
		title := strings.TrimSpace(strings.TrimLeft(t, "#"))
		if title == "" || seen[title] {
			continue
		}
		low := strings.ToLower(title)
		if strings.Contains(low, "license") || strings.Contains(low, "许可证") ||
			strings.Contains(low, "changelog") || strings.Contains(low, "更新日志") || isVersionHeading(title) {
			continue
		}
		seen[title] = true
		out = append(out, strings.Repeat("#", level)+" "+title)
		if len(out) >= limit {
			break
		}
	}
	return strings.Join(out, "\n")
}

// sourceOutline 在未配置模型时，直接按资料中的 Markdown 章节生成课程骨架。
func sourceOutline(plan *Plan, source string) (Outline, bool) {
	source = strings.TrimSpace(source)
	if len([]rune(source)) < 300 {
		return Outline{}, false
	}
	type mod struct {
		title   string
		lessons []OutlineLesson
	}
	var mods []mod
	inFence := false
	for _, line := range strings.Split(source, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		level := 0
		for level < len(t) && level < 4 && t[level] == '#' {
			level++
		}
		if level < 2 || level > 3 {
			continue
		}
		title := strings.TrimSpace(strings.TrimLeft(t, "#"))
		if title == "" {
			continue
		}
		low := strings.ToLower(title)
		if strings.Contains(low, "license") || strings.Contains(low, "许可证") ||
			strings.Contains(low, "changelog") || strings.Contains(low, "更新日志") || isVersionHeading(title) {
			continue
		}
		if level == 2 {
			mods = append(mods, mod{title: title})
		} else if len(mods) > 0 {
			mods[len(mods)-1].lessons = append(mods[len(mods)-1].lessons, OutlineLesson{
				Title:     title,
				Objective: "理解资料中的「" + title + "」，能复述其关键内容与使用场景。",
				Keywords:  []string{title},
			})
		}
	}
	total := 0
	for i := range mods {
		if len(mods[i].lessons) == 0 {
			mods[i].lessons = []OutlineLesson{{
				Title:     mods[i].title,
				Objective: "梳理资料中的「" + mods[i].title + "」章节，提炼可执行的学习要点。",
				Keywords:  []string{mods[i].title},
			}}
		}
		if len(mods[i].lessons) > 6 {
			mods[i].lessons = mods[i].lessons[:6]
		}
		total += len(mods[i].lessons)
	}
	if len(mods) < 2 || total < 4 {
		return Outline{}, false
	}
	if len(mods) > 8 {
		mods = mods[:8]
	}
	o := Outline{
		Title:   plan.Topic,
		Summary: "基于你提供的资料整理的课程结构：优先覆盖资料中的真实章节与功能，而不是按主题泛化。",
	}
	for _, m := range mods {
		o.Modules = append(o.Modules, OutlineModule{
			Title:   m.title,
			Summary: "来自你提供的资料",
			Lessons: m.lessons,
		})
	}
	return o, true
}

func quoteLines(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := range lines {
		lines[i] = "> " + lines[i]
	}
	return strings.Join(lines, "\n")
}
