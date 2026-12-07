package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func extractJSONObject(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		if i := strings.Index(s, "\n"); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	}
	start := strings.Index(s, "{")
	if start < 0 {
		return s
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return s[start:]
}

func (s *Server) generateOutline(ctx context.Context, cfg LLMSettings, plan *Plan, source string, research []SearchResult) (Outline, error) {
	if !cfg.Configured() {
		return demoOutline(plan, source), nil
	}
	system := "你是 StudyHub 的课程设计师，擅长把任何主题拆成循序渐进、可执行的学习路径。当学习者提供参考资料时，你必须优先依据资料，而不是凭模型记忆猜测。你只输出严格合法的 JSON，不输出解释、注释或 Markdown 代码块。"
	goal := plan.Goal
	if strings.TrimSpace(goal) == "" {
		goal = "（学习者未填写，请按该主题的通用目标设计）"
	}
	prereq := strings.TrimSpace(plan.Prerequisites)
	if prereq == "" {
		prereq = "（未填写）"
	}
	styleDesc := map[string]string{
		"原理优先": "重视原理、推导与“为什么”，先建立机制，再通过练习巩固。",
		"应用优先": "先给可运行、可操作的最小例子，理论够用即可；多安排项目、案例和练习，强调“跑起来”。",
		"平衡":   "理论与实践交替：先建立直觉，再补充原理，最后用练习检验。",
	}[plan.Style]
	if styleDesc == "" {
		styleDesc = "理论与实践交替，兼顾理解与应用。"
	}
	prereqDesc := map[string]string{
		"auto":         "如果前置知识中有未掌握或不确定的项，请把「前置补强」作为第一个模块（2-3 节）；如果都已掌握，则不必重复。",
		"skip":         "默认学习者已经具备所列前置知识，不需要安排补课。",
		"just_in_time": "不单独安排前置模块；在用到相关前置知识时，用简短回顾或“补丁课”穿插。",
	}[plan.PrereqMode]
	if prereqDesc == "" {
		prereqDesc = "根据前置知识情况灵活安排。"
	}
	lessonsTarget := "12-16 节"
	if plan.DailyMinutes <= 20 {
		lessonsTarget = "8-12 节"
	} else if plan.DailyMinutes >= 60 {
		lessonsTarget = "18-24 节"
	}

	sourceBlock := ""
	if strings.TrimSpace(source) != "" {
		headings := sourceHeadingList(source, 100)
		sourceBlock = fmt.Sprintf(`

学习者提供的参考资料（可能不完整）。
资料章节清单：
%s

资料节选：
<资料>
%s
</资料>

资料使用要求（非常重要）：
1. 课程必须围绕资料中的真实概念、模块、流程、术语、命令、文件与章节展开，优先使用资料里的名称。
2. 不要引入资料之外的产品、公司、功能或版本；不要编造 API、命令、配置或数据。
3. 不要只写“了解 / 认识 / 概述”这类空泛课时。每节课必须落到资料中的具体章节、功能或设计。
4. 资料未覆盖但学习目标需要的内容，明确标注“资料未覆盖，待补充”，不要凭空补全。
5. 如果资料与学习主题明显不匹配，请在 summary 中指出，而不是硬编课程。
6. summary 中说明“本课程基于学习者提供的资料整理”。`, headings, excerptRunes(source, 12000))
	}
	researchBlock := ""
	if len(research) > 0 {
		researchBlock = fmt.Sprintf(`

网络检索结果（真实链接，供延伸阅读参考）：
%s

检索结果使用要求：
1. 不要编造新的 URL；如需推荐延伸阅读，只能引用上述链接。
2. 只使用与主题相关的条目，不要照搬无关内容。
3. 如果检索结果与学习者资料冲突，以学习者资料为准，并在 summary 中指出差异。`, researchDigest(research))
	}

	user := fmt.Sprintf(`为一位学习者设计学习大纲。
学习主题：%s
学习目标：%s
当前水平：%s
每天可投入时间：%d 分钟
学习风格：%s（%s）
前置知识：%s
前置处理方式：%s
%s%s

要求：
1. 设计 5-7 个模块，每个模块 2-4 节课，总计约 %s（按每日时间控制容量）。
2. 课时标题要具体、可执行；每节课用一句话写清可检验的学习目标。
3. 模块之间循序渐进，最后安排一个综合应用或复盘模块。
4. 若学习风格偏应用，多安排项目、案例与动手练习；若偏原理，多安排推导、机制解释与对比。
5. 若学习风格为「应用优先」，而前置知识偏理论（例如高等数学、线性代数），可以采用“先跑起来”的路径：先用工具/示例跑通，把前置知识拆成按需补丁，不要求学习者先学完所有理论。
6. 为每节课给出 3-5 个用于检索外部学习资源的关键词（不要编造网址）。
6. 全部使用简体中文。

输出 JSON：
{"title":"课程标题","summary":"80 字以内的课程简介","modules":[{"title":"模块名","summary":"一句话模块说明","lessons":[{"title":"课时名","objective":"学完能做什么","keywords":["关键词1","关键词2","关键词3"]}]}]}`,
		plan.Topic, goal, plan.Level, plan.DailyMinutes, plan.Style, styleDesc, prereq, prereqDesc, sourceBlock, researchBlock, lessonsTarget)

	ctx, cancel := contextWithTimeout(ctx, 180)
	defer cancel()
	raw, err := s.llmComplete(ctx, cfg, system, []LLMMessage{{Role: "user", Content: user}}, 0.7, 6000)
	if err != nil {
		return Outline{}, err
	}
	var outline Outline
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &outline); err != nil {
		return Outline{}, fmt.Errorf("AI 返回的课程结构无法解析，请重试")
	}
	outline = normalizeOutline(outline, plan.Topic)
	if len(outline.Modules) == 0 {
		return Outline{}, errors.New("AI 未生成有效课程结构，请重试")
	}
	return outline, nil
}

func normalizeOutline(o Outline, topic string) Outline {
	o.Title = strings.TrimSpace(o.Title)
	if o.Title == "" {
		o.Title = topic
	}
	o.Summary = truncateRunes(strings.TrimSpace(o.Summary), 180)
	o.DesignNotes = truncateRunes(strings.TrimSpace(o.DesignNotes), 9000)
	modules := make([]OutlineModule, 0, len(o.Modules))
	for _, m := range o.Modules {
		m.Title = truncateRunes(strings.TrimSpace(m.Title), 120)
		m.Summary = truncateRunes(strings.TrimSpace(m.Summary), 200)
		m.Objective = truncateRunes(strings.TrimSpace(m.Objective), 320)
		m.Why = truncateRunes(strings.TrimSpace(m.Why), 500)
		lessons := make([]OutlineLesson, 0, len(m.Lessons))
		for _, l := range m.Lessons {
			l.Title = truncateRunes(strings.TrimSpace(l.Title), 120)
			l.Objective = truncateRunes(strings.TrimSpace(l.Objective), 260)
			l.Why = truncateRunes(strings.TrimSpace(l.Why), 500)
			l.Assessment = truncateRunes(strings.TrimSpace(l.Assessment), 400)
			l.KeyConcepts = normalizeStringList(l.KeyConcepts, 8, 60)
			l.SourceRefs = normalizeStringList(l.SourceRefs, 8, 160)
			if l.Title == "" {
				continue
			}
			seen := map[string]bool{}
			keywords := make([]string, 0, 5)
			for _, k := range l.Keywords {
				k = truncateRunes(strings.TrimSpace(k), 30)
				if k == "" || seen[strings.ToLower(k)] {
					continue
				}
				seen[strings.ToLower(k)] = true
				keywords = append(keywords, k)
				if len(keywords) >= 5 {
					break
				}
			}
			l.Keywords = keywords
			lessons = append(lessons, l)
		}
		if m.Title == "" || len(lessons) == 0 {
			continue
		}
		m.Lessons = lessons
		modules = append(modules, m)
	}
	if len(modules) > 8 {
		modules = modules[:8]
	}
	total := 0
	for i := range modules {
		if len(modules[i].Lessons) > 8 {
			modules[i].Lessons = modules[i].Lessons[:8]
		}
		total += len(modules[i].Lessons)
	}
	if total > 40 {
		modules = modules[:6]
	}
	o.Modules = modules
	return o
}

func normalizeStringList(items []string, maxItems, maxRunes int) []string {
	out := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		item = truncateRunes(strings.TrimSpace(item), maxRunes)
		if item == "" || seen[strings.ToLower(item)] {
			continue
		}
		seen[strings.ToLower(item)] = true
		out = append(out, item)
		if len(out) >= maxItems {
			break
		}
	}
	return out
}

func (s *Server) generateLessonContent(ctx context.Context, cfg LLMSettings, plan *Plan, moduleTitle string, lesson *Lesson, source string, web []WebResource) (string, error) {
	if !cfg.Configured() {
		return demoLessonContent(plan, moduleTitle, lesson, source), nil
	}
	system := "你是 StudyHub 的授课导师，擅长把知识讲得具体、可操作。你输出简体中文 Markdown 讲义，不输出 HTML。"
	styleHint := "理论与实践交替，兼顾理解与应用。"
	if plan.Style == "原理优先" {
		styleHint = "重视原理与推导：解释“为什么”，展示关键推导或机制，再给练习。"
	} else if plan.Style == "应用优先" {
		styleHint = "以应用为先：先给一个可运行、可操作的最小例子，再解释够用的原理，多给动手任务。"
	}
	prereq := strings.TrimSpace(plan.Prerequisites)
	if prereq == "" {
		prereq = "未填写"
	}
	keywords := strings.TrimSpace(lesson.Keywords)
	if keywords == "" {
		keywords = "未提供"
	}
	sourceBlock := ""
	if src := retrieveSource(source, lesson.Title+" "+lesson.Objective+" "+lesson.Keywords+" "+moduleTitle, 5200); src != "" {
		sourceBlock = fmt.Sprintf(`

学习者提供的资料节选：
<资料>
%s
</资料>

资料使用要求（非常重要）：
- 讲义必须优先依据上述资料，概念、流程、命令、文件与章节名尽量与资料保持一致。
- 资料没有覆盖的内容，明确写“资料未覆盖”，不要编造项目细节。
- 不要把与资料无关的通用套话当成讲义主体。`, src)
	}
	webBlock := ""
	if len(web) > 0 {
		var sb strings.Builder
		sb.WriteString("\n\n网络检索到的补充资料（仅供拓展，不必全部使用）：\n")
		n := 0
		for _, w := range web {
			if n >= 5 {
				break
			}
			sb.WriteString("- " + w.Title + "：" + truncateRunes(w.Snippet, 160) + "\n")
			n++
		}
		webBlock = sb.String()
	}
	user := fmt.Sprintf(`为下面这节课写一份适合自学的讲义。
课程主题：%s
课程目标：%s
学习者水平：%s
学习风格：%s（%s）
前置知识：%s
所属模块：%s
本节标题：%s
本节目标：%s
检索关键词：%s
%s%s

要求：
1. 1200-1800 字，使用简体中文 Markdown；不要使用一级标题，从二级标题开始。
2. 必须包含以下结构：本节目标、为什么重要、核心概念（含类比）、分步讲解、一个完整示例或演示、动手练习、常见误区、小结、自测清单、延伸阅读方向。
3. 示例要具体：应用优先时给可运行代码/操作步骤；原理优先时展示推导或机制；平衡时两者兼顾。
4. 动手练习给 2-3 个任务，提供思路提示，但不要把完整答案直接写出来。
5. 自测清单使用 Markdown 任务列表（- [ ] 条目）。
6. 延伸阅读方向只给检索关键词和资源类型（如“官方文档、公开课、可视化”），不要编造具体网址。
7. 语言具体、友好，避免空话套话；涉及公式时用文字或行内代码表达。`,
		plan.Topic, plan.Goal, plan.Level, plan.Style, styleHint, prereq, moduleTitle,
		lesson.Title, lesson.Objective, keywords, sourceBlock, webBlock)

	ctx, cancel := contextWithTimeout(ctx, 240)
	defer cancel()
	content, err := s.llmComplete(ctx, cfg, system, []LLMMessage{{Role: "user", Content: user}}, 0.7, 6000)
	if err != nil {
		return "", err
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return "", errors.New("AI 未返回讲义内容")
	}
	return content, nil
}

func (s *Server) generateQuiz(ctx context.Context, cfg LLMSettings, lesson *Lesson, content string, source string) ([]GeneratedQuestion, error) {
	if !cfg.Configured() {
		return nil, errors.New("尚未配置 AI 模型，暂时无法生成随堂练习")
	}
	system := "你是 StudyHub 的出题老师。你只输出严格合法的 JSON，不输出解释、注释或 Markdown 代码块。"
	sourceBlock := ""
	if src := retrieveSource(source, lesson.Title+" "+lesson.Objective+" "+lesson.Keywords, 3500); src != "" {
		sourceBlock = fmt.Sprintf(`

学习者提供的参考资料节选：
<资料>
%s
</资料>`, src)
	}
	user := fmt.Sprintf(`基于下面的讲义和参考资料，为学习者出 5 道单选题，用于检验是否真正理解。
讲义标题：%s
讲义内容：
%s
%s

要求：
1. 5 道题覆盖不同知识点，难度由浅入深。
2. 每题 4 个选项，干扰项合理，不能出现明显凑数的选项。
3. explanation 用一两句话说明为什么选它，并指出易错点。
4. 题目必须考查资料/讲义中的具体概念、流程、命令或设计，不要出“哪种学习方式最有效”这类泛论题；资料未覆盖的内容不要出题。
5. 全部使用简体中文。

输出 JSON：
{"questions":[{"question":"题干","options":["选项A","选项B","选项C","选项D"],"answer":0,"explanation":"解析"}]}
answer 是正确选项的下标（0-3）。`,
		lesson.Title, truncateRunes(content, 6000), sourceBlock)

	ctx, cancel := contextWithTimeout(ctx, 180)
	defer cancel()
	raw, err := s.llmComplete(ctx, cfg, system, []LLMMessage{{Role: "user", Content: user}}, 0.4, 4096)
	if err != nil {
		return nil, err
	}
	var payload struct {
		Questions []GeneratedQuestion `json:"questions"`
	}
	if err := json.Unmarshal([]byte(extractJSONObject(raw)), &payload); err != nil {
		return nil, errors.New("AI 返回的题目无法解析，请重试")
	}
	out := make([]GeneratedQuestion, 0, len(payload.Questions))
	for _, q := range payload.Questions {
		q.Question = strings.TrimSpace(q.Question)
		q.Explanation = strings.TrimSpace(q.Explanation)
		if q.Question == "" || len(q.Options) < 2 || q.Answer < 0 || q.Answer >= len(q.Options) {
			continue
		}
		if len(q.Options) > 4 {
			q.Options = q.Options[:4]
			if q.Answer >= 4 {
				continue
			}
		}
		for i := range q.Options {
			q.Options[i] = strings.TrimSpace(q.Options[i])
		}
		out = append(out, q)
	}
	if len(out) == 0 {
		return nil, errors.New("AI 未生成有效题目，请重试")
	}
	if len(out) > 5 {
		out = out[:5]
	}
	return out, nil
}

func tutorSystemPrompt(plan *Plan, lesson *Lesson, content string, source string) string {
	goal := plan.Goal
	if strings.TrimSpace(goal) == "" {
		goal = "掌握该主题的核心知识并能实际运用"
	}
	sourceBlock := ""
	if src := retrieveSource(source, lesson.Title+" "+lesson.Objective+" "+lesson.Keywords, 2600); src != "" {
		sourceBlock = fmt.Sprintf("\n学习者提供的参考资料节选：\n<资料>\n%s\n</资料>\n", src)
	}
	styleHint := "理论与实践交替。"
	if plan.Style == "原理优先" {
		styleHint = "学习者偏原理：多解释机制、推导和“为什么”。"
	} else if plan.Style == "应用优先" {
		styleHint = "学习者偏应用：多给可操作示例、代码或步骤，理论够用即可。"
	}
	return fmt.Sprintf(`你是 StudyHub 的 AI 学习伙伴，正在辅导一位学习者学习「%s」。
课程目标：%s
学习风格：%s（%s）
当前课时：%s
本节目标：%s
讲义摘要：
%s
%s

回答要求：
1. 始终使用简体中文。
2. 先直接回应用户的问题，再用一个具体例子或追问帮助他理解。
3. 控制在 350 字以内，除非用户明确要求展开。
4. 多用引导式提问，帮助学习者自己得出结论；不要直接替学习者完成作业。
5. 不要编造事实或网址；不确定时说明不确定，并建议如何查证。
6. 如果提供了参考资料，优先依据资料回答，尽量使用资料中的术语与章节名；资料里没有的内容明确说“提供的资料中没有”，不要用记忆编造项目细节。`,
		plan.Topic, goal, plan.Style, styleHint, lesson.Title, lesson.Objective, truncateRunes(content, 2500), sourceBlock)
}
