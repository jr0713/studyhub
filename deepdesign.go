package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const deepDesignBudget = 240000

type DesignEvent struct {
	Type        string       `json:"type"`
	RunID       int64        `json:"run_id,omitempty"`
	Seq         int          `json:"seq,omitempty"`
	Phase       string       `json:"phase,omitempty"`
	Title       string       `json:"title,omitempty"`
	Status      string       `json:"status,omitempty"`
	Detail      string       `json:"detail,omitempty"`
	Tokens      int          `json:"tokens,omitempty"`
	Error       string       `json:"error,omitempty"`
	Plan        any          `json:"plan,omitempty"`
	DesignNotes string       `json:"design_notes,omitempty"`
	Usage       *usageLedger `json:"usage,omitempty"`
}

type fetchedPage struct {
	Title string
	URL   string
	Text  string
}

type agentAnalysis struct {
	TopicReality     string `json:"topic_reality"`
	LearnerGap       string `json:"learner_gap"`
	TargetCapability string `json:"target_capability"`
	CoreConcepts     []struct {
		Name          string   `json:"name"`
		Why           string   `json:"why"`
		Difficulty    int      `json:"difficulty"`
		Prerequisites []string `json:"prerequisites"`
	} `json:"core_concepts"`
	Misconceptions    []string `json:"misconceptions"`
	ResearchQuestions []string `json:"research_questions"`
	PracticeProjects  []string `json:"practice_projects"`
	Risks             []string `json:"risks"`
	DesignPrinciples  []string `json:"design_principles"`
}

type agentConceptMap struct {
	Concepts []struct {
		Name          string   `json:"name"`
		Definition    string   `json:"definition"`
		Difficulty    int      `json:"difficulty"`
		DependsOn     []string `json:"depends_on"`
		Misconception string   `json:"misconception"`
		MasteryCheck  string   `json:"mastery_check"`
	} `json:"concepts"`
	LearningOrder    []string `json:"learning_order"`
	Checkpoints      []string `json:"checkpoints"`
	PracticeSequence []string `json:"practice_sequence"`
}

type agentCritique struct {
	Verdict string `json:"verdict"`
	Score   int    `json:"score"`
	Issues  []struct {
		Level   string `json:"level"`
		Area    string `json:"area"`
		Problem string `json:"problem"`
		Fix     string `json:"fix"`
	} `json:"issues"`
	MissingConcepts []string `json:"missing_concepts"`
	Strengths       []string `json:"strengths"`
}

type deepDesignAgent struct {
	s        *Server
	cfg      LLMSettings
	userID   int64
	planID   int64
	runID    int64
	plan     *Plan
	source   string
	research []SearchResult
	fetched  []fetchedPage
	ledger   *usageLedger
	seq      int
	emit     func(DesignEvent)
}

func truncateText(s string, n int) string {
	return truncateRunes(strings.TrimSpace(s), n)
}

func prereqModeText(mode string) string {
	switch mode {
	case "skip":
		return "跳过前置"
	case "just_in_time":
		return "用到再补"
	default:
		return "自动补课"
	}
}

func (a *deepDesignAgent) startStep(phase, title string) int {
	a.seq++
	a.emit(DesignEvent{Type: "step", Seq: a.seq, Phase: phase, Title: title, Status: "running"})
	return a.seq
}

func (a *deepDesignAgent) finishStep(seq int, phase, title, status, detail string, tokens int) {
	detail = truncateText(detail, 6000)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	_ = a.s.store.AddAgentStep(ctx, a.runID, seq, phase, title, status, detail, tokens)
	cancel()
	a.emit(DesignEvent{Type: "step", Seq: seq, Phase: phase, Title: title, Status: status, Detail: detail, Tokens: tokens})
}

func (a *deepDesignAgent) callJSON(ctx context.Context, purpose, system, user string, out any, maxTokens int) (int, error) {
	if a.ledger.Total >= deepDesignBudget {
		return 0, errors.New("深度设计已达到 Token 预算上限")
	}
	before := a.ledger.Total
	lastErr := error(nil)
	for attempt := 0; attempt < 2; attempt++ {
		if a.ledger.Total >= deepDesignBudget {
			return a.ledger.Total - before, errors.New("深度设计已达到 Token 预算上限")
		}
		uctx := withUsageContext(ctx, usageContext{
			UserID: a.userID, PlanID: a.planID, PlanTopic: a.plan.Topic, Purpose: purpose,
		})
		text, err := a.s.llmComplete(uctx, a.cfg, system, []LLMMessage{{Role: "user", Content: user}}, 0.35, maxTokens)
		if err != nil {
			if errors.Is(err, errOutputTruncated) {
				lastErr = err
				if maxTokens < 8000 {
					maxTokens = 8000
				}
				user = "上一次输出因 max_tokens 被截断，JSON 没有闭合。请显著压缩输出：删除解释性长句，只保留 JSON 必需字段，控制数组长度，确保完整闭合。只输出严格合法的 JSON。\n\n" + user
				continue
			}
			if errors.Is(err, errThinkingOnly) {
				lastErr = err
				if maxTokens < 8000 {
					maxTokens = 8000
				}
				user = "上一次只返回了思考内容，没有最终答案。不要输出任何思考过程、分析或解释，直接输出最终 JSON。\n\n" + user
				continue
			}
			return a.ledger.Total - before, err
		}
		if err := json.Unmarshal([]byte(extractJSONObject(text)), out); err == nil {
			return a.ledger.Total - before, nil
		} else {
			lastErr = err
		}
		user = "上一次输出无法解析为 JSON。请只输出严格合法的 JSON，不要输出解释、注释或 Markdown 代码块。\n\n" + user
	}
	if errors.Is(lastErr, errOutputTruncated) {
		return a.ledger.Total - before, errors.New("模型输出被 max_tokens 截断，无法形成完整 JSON；请改用输出上限更大的模型，或减少资料/课时规模")
	}
	if errors.Is(lastErr, errThinkingOnly) {
		return a.ledger.Total - before, errors.New("模型只返回了思考内容，没有给出最终 JSON；请换用非推理/输出上限更大的模型")
	}
	return a.ledger.Total - before, fmt.Errorf("模型多次返回无法解析的 JSON: %v", lastErr)
}

func (a *deepDesignAgent) profileBlock() string {
	goal := strings.TrimSpace(a.plan.Goal)
	if goal == "" {
		goal = "未填写"
	}
	prereq := strings.TrimSpace(a.plan.Prerequisites)
	if prereq == "" {
		prereq = "未填写"
	}
	src := retrieveSource(a.source, a.plan.Topic+" "+a.plan.Goal, 9000)
	if src == "" {
		src = "未提供参考资料"
	}
	research := researchDigest(a.research)
	if research == "" {
		research = "暂无网络检索结果"
	}
	var fetched strings.Builder
	for i, p := range a.fetched {
		if i >= 3 {
			break
		}
		fetched.WriteString(fmt.Sprintf("\n\n【网页 %d】%s\n%s", i+1, p.Title, truncateText(p.Text, 4200)))
	}
	return fmt.Sprintf(`学习者信息：
- 学习主题：%s
- 学习目标：%s
- 当前水平：%s
- 学习风格：%s
- 前置知识：%s
- 前置处理：%s
- 每日投入：%d 分钟

参考资料节选：
%s

网络检索结果：
%s
%s`, a.plan.Topic, goal, a.plan.Level, a.plan.Style, prereq,
		prereqModeText(a.plan.PrereqMode), a.plan.DailyMinutes, src, research, fetched.String())
}

func (a *deepDesignAgent) analysisPrompt() string {
	return a.profileBlock() + `

请先做严谨的领域与学习者分析，不要直接写课程目录。需要：
1. 判断这个主题在资料与检索中到底是什么，是否存在同名产品/概念混淆，边界在哪里。
2. 分析学习者从当前水平到目标能力的真实差距。
3. 拆出核心概念，标注难度、依赖和为什么重要。
4. 找出常见误区与最容易学错的地方。
5. 提出最多 4 个还需要联网补充研究的问题。
6. 设计实践项目、风险与课程设计原则。

只输出 JSON，内容精炼：
{
  "topic_reality":"主题的真实边界与可能的同名混淆（120 字内）",
  "learner_gap":"学习者差距分析（120 字内）",
  "target_capability":"完成后可验证的能力，用行为描述（120 字内）",
  "core_concepts":[{"name":"概念","why":"为什么重要（40 字内）","difficulty":1,"prerequisites":["依赖概念"]}],
  "misconceptions":["常见误区（每条 40 字内，最多 4 条）"],
  "research_questions":["需要补充检索的问题（最多 3 个）"],
  "practice_projects":["实践项目（最多 4 个）"],
  "risks":["学习风险（最多 4 个）"],
  "design_principles":["路线设计原则（最多 5 条）"]
}
请直接输出最终 JSON，不要长篇推理；核心概念不超过 6 个，每个前置依赖不超过 2 个。`
}

func (a *deepDesignAgent) analysisDetail(an *agentAnalysis) string {
	var sb strings.Builder
	sb.WriteString("### 主题判断\n" + an.TopicReality + "\n\n")
	sb.WriteString("### 学习者差距\n" + an.LearnerGap + "\n\n")
	sb.WriteString("### 目标能力\n" + an.TargetCapability + "\n\n")
	sb.WriteString("### 核心概念\n")
	for _, c := range an.CoreConcepts {
		sb.WriteString(fmt.Sprintf("- **%s**（难度 %d）：%s\n", c.Name, c.Difficulty, c.Why))
	}
	if len(an.Misconceptions) > 0 {
		sb.WriteString("\n### 常见误区\n")
		for _, m := range an.Misconceptions {
			sb.WriteString("- " + m + "\n")
		}
	}
	if len(an.ResearchQuestions) > 0 {
		sb.WriteString("\n### 待研究问题\n")
		for _, q := range an.ResearchQuestions {
			sb.WriteString("- " + q + "\n")
		}
	}
	return sb.String()
}

func (a *deepDesignAgent) conceptPrompt(an *agentAnalysis) string {
	j, _ := json.Marshal(an)
	src := retrieveSource(a.source, a.plan.Topic+" "+a.plan.Goal, 7000)
	research := researchDigest(a.research)
	return fmt.Sprintf(`基于下面的需求分析、资料与检索结果，为「%s」建立概念依赖图。
需求分析 JSON：
%s

资料节选：
%s

网络检索：
%s

要求：
- 提炼 8-20 个核心概念，给出定义、难度 1-5、依赖、常见误解、掌握检验方式。
- 给出正确的学习顺序，前置概念必须排在后面概念之前。
- 设计 3-6 个阶段检查点与练习序列。
- 只输出 JSON：
{
 "concepts":[{"name":"","definition":"","difficulty":1,"depends_on":[""],"misconception":"","mastery_check":""}],
 "learning_order":[""],
 "checkpoints":[""],
 "practice_sequence":[""]
}`, a.plan.Topic, truncateText(string(j), 6000), src, research)
}

func (a *deepDesignAgent) draftPrompt(an *agentAnalysis, cm *agentConceptMap) string {
	aj, _ := json.Marshal(an)
	cj, _ := json.Marshal(cm)
	lessons := "20-30"
	switch {
	case a.plan.DailyMinutes <= 20:
		lessons = "16-24"
	case a.plan.DailyMinutes >= 60:
		lessons = "26-40"
	}
	src := retrieveSource(a.source, a.plan.Topic+" "+a.plan.Goal, 6500)
	research := researchDigest(a.research)
	return fmt.Sprintf(`你是资深课程设计师。基于需求分析与概念图，为「%s」设计一条**有深度、可执行**的学习路线。

学习者信息：
- 目标：%s
- 水平：%s
- 风格：%s
- 前置知识：%s
- 前置处理：%s
- 每日时间：%d 分钟

需求分析 JSON：
%s

概念图 JSON：
%s

资料节选：
%s

网络检索结果：
%s

硬性要求：
1. 设计 6-9 个模块，约 %s 课时；模块之间必须循序渐进，前置概念先学。
2. 每个模块必须有 objective（可验证的模块产出）和 why（为什么在这个位置学）。
3. 每节课必须有：
   - objective：学完能做到什么，必须可检验；
   - why：为什么需要这节课，与前后内容的关系；
   - key_concepts：2-4 个核心概念；
   - assessment：如何验收（练习/产出/复述/测试）；
   - source_refs：资料中的章节名或文件名（不要写 URL）；
   - keywords：3-5 个检索关键词。
4. 严禁“了解/认识/概述”式空泛课时；每节课都要能直接教、直接练。
5. 覆盖概念图中的核心概念与检查点；资料未覆盖的内容明确标注“资料未覆盖，需补充”。
6. 应用优先时多安排项目与最小可运行示例；原理优先时解释机制、推导与对比；平衡时交替。
7. design_notes 使用 Markdown，必须包含：学习策略、阶段里程碑、前置与补课方式、关键难点与误区、验收方式、资料依据、风险与调整。
8. 不要编造资料之外的 API、命令、版本或产品；不要生成 URL。

只输出 JSON：
{
 "title":"路线标题",
 "summary":"120 字以内简介",
 "design_notes":"Markdown 设计说明",
 "modules":[{
   "title":"模块名","summary":"模块说明","objective":"模块产出","why":"为什么现在学",
   "lessons":[{
     "title":"课时名","objective":"可检验目标","why":"为什么学","key_concepts":["概念"],
     "assessment":"验收方式","source_refs":["资料章节"],"keywords":["关键词"]
   }]
 }]
}`, a.plan.Topic, a.plan.Goal, a.plan.Level, a.plan.Style, a.plan.Prerequisites,
		prereqModeText(a.plan.PrereqMode), a.plan.DailyMinutes,
		truncateText(string(aj), 6000), truncateText(string(cj), 8000), src, research, lessons)
}

func compactOutlineForCritique(o *Outline) string {
	var sb strings.Builder
	sb.WriteString("路线标题：" + o.Title + "\n简介：" + truncateText(o.Summary, 200) + "\n")
	if o.DesignNotes != "" {
		sb.WriteString("设计说明摘要：\n" + truncateText(o.DesignNotes, 1200) + "\n")
	}
	for i, m := range o.Modules {
		sb.WriteString(fmt.Sprintf("\n模块 %d：%s\n模块目标：%s\n模块原因：%s\n",
			i+1, m.Title, truncateText(m.Objective, 160), truncateText(m.Why, 160)))
		for j, l := range m.Lessons {
			sb.WriteString(fmt.Sprintf("  %d.%d %s | 目标：%s | 概念：%s | 验收：%s\n",
				i+1, j+1, l.Title, truncateText(l.Objective, 120),
				truncateText(strings.Join(l.KeyConcepts, "、"), 100), truncateText(l.Assessment, 120)))
		}
	}
	return sb.String()
}

func compactConceptMapForCritique(cm *agentConceptMap) string {
	var sb strings.Builder
	for _, c := range cm.Concepts {
		sb.WriteString(fmt.Sprintf("- %s（难度 %d，依赖：%s）：%s\n",
			c.Name, c.Difficulty, strings.Join(c.DependsOn, "、"), truncateText(c.Definition, 100)))
	}
	if len(cm.LearningOrder) > 0 {
		sb.WriteString("学习顺序：" + strings.Join(cm.LearningOrder, " → ") + "\n")
	}
	if len(cm.Checkpoints) > 0 {
		sb.WriteString("检查点：" + strings.Join(cm.Checkpoints, "；") + "\n")
	}
	return sb.String()
}

func (a *deepDesignAgent) critiquePrompt(o *Outline, cm *agentConceptMap) string {
	src := retrieveSource(a.source, a.plan.Topic+" "+a.plan.Goal, 2500)
	return fmt.Sprintf(`你是极其严格、挑剔的课程评审专家。请审查下面这条学习路线，重点找：
- 是否只是目录拼接、内容浅显、缺少可教可练的实质；
- 前置顺序是否错误，概念依赖是否断裂；
- 概念图里的核心概念是否被遗漏；
- 每节课的 assessment 是否真的可验收；
- 时间安排是否现实，是否有冗余或凑数课时；
- 是否偏离资料、是否编造项目细节；
- 是否匹配学习者的风格与水平。

学习者：%s，目标：%s，水平：%s，风格：%s，每日 %d 分钟。

概念图摘要：
%s

资料节选：
%s

待审查路线（压缩表示，包含模块/课时编号、目标、概念、验收）：
%s

只输出 JSON，不要输出思考过程或解释：
{
 "verdict":"pass 或 revise",
 "score":0,
 "issues":[{"level":"high/medium/low","area":"","problem":"","fix":""}],
 "missing_concepts":[""],
 "strengths":[""]
}
评分高于 85 且没有 high/medium 问题才可 pass。`, a.plan.Topic, a.plan.Goal, a.plan.Level, a.plan.Style,
		a.plan.DailyMinutes, compactConceptMapForCritique(cm), src, compactOutlineForCritique(o))
}

func (a *deepDesignAgent) revisePrompt(o *Outline, c *agentCritique) string {
	oj, _ := json.Marshal(o)
	cj, _ := json.Marshal(c)
	return fmt.Sprintf(`请根据评审意见修订学习路线。不要添加凑数内容，必须真正修复问题，并保持资料依据。

原路线 JSON：
%s

评审意见 JSON：
%s

修订要求：
- 修复所有 high/medium 问题；
- 补上被遗漏的核心概念；
- 调整错误的前置顺序；
- 把空泛课时改成可教可练的具体课时；
- 保持模块 objective/why 与每节课的 objective/why/key_concepts/assessment/source_refs/keywords；
- 更新 design_notes，记录修订后的策略与验收方式；
- 不要编造资料之外的细节，不要生成 URL。

只输出与原路线相同结构的 JSON（title/summary/design_notes/modules）。`, truncateText(string(oj), 22000), truncateText(string(cj), 6000))
}

func critiqueBrief(c *agentCritique) string {
	if c == nil {
		return ""
	}
	var sb strings.Builder
	for _, issue := range c.Issues {
		if issue.Level == "low" {
			continue
		}
		sb.WriteString(fmt.Sprintf("- [%s] %s：%s；修复：%s\n", issue.Level, issue.Area, issue.Problem, issue.Fix))
	}
	if len(c.MissingConcepts) > 0 {
		sb.WriteString("- 遗漏概念：" + strings.Join(c.MissingConcepts, "、") + "\n")
	}
	return sb.String()
}

func (a *deepDesignAgent) skeletonPrompt(an *agentAnalysis, cm *agentConceptMap, critique *agentCritique, previous *Outline) string {
	aj, _ := json.Marshal(an)
	cj, _ := json.Marshal(cm)
	lessons := "20-30"
	switch {
	case a.plan.DailyMinutes <= 20:
		lessons = "16-22"
	case a.plan.DailyMinutes >= 60:
		lessons = "26-36"
	}
	src := retrieveSource(a.source, a.plan.Topic+" "+a.plan.Goal, 5000)
	research := researchDigest(a.research)
	revision := ""
	if previous != nil {
		pj, _ := json.Marshal(previous)
		revision = fmt.Sprintf(`

这是上一版路线骨架：
%s

严格评审意见：
%s

请针对评审意见重写骨架：修复前置顺序、概念遗漏和结构问题，不要添加凑数内容，不要照搬有问题的部分。`, truncateText(string(pj), 12000), critiqueBrief(critique))
	}
	return fmt.Sprintf(`为「%s」设计学习路线的**骨架**（本阶段不要展开每节课的完整细节，后面会逐模块展开）。
学习者目标：%s；水平：%s；风格：%s；每日 %d 分钟；前置：%s。

需求分析 JSON：
%s

概念图 JSON：
%s

资料节选：
%s

网络检索：
%s
%s

要求：
1. 设计 6-8 个模块，约 %s 课时；模块顺序必须符合概念依赖。
2. 每个模块给出 title、summary、objective（可验证产出）、why（为什么在这个位置学）。
3. 每节课只给出 title 和 objective（一句话、可检验），暂不写 key_concepts/assessment。
4. design_notes 使用 Markdown，控制在 1200 字以内，包含：学习策略、阶段里程碑、前置与补课、关键难点与误区、验收方式、资料依据、风险。
5. 严禁“了解/认识/概述”式空泛课时；不要编造资料之外的细节或 URL。
6. 只输出 JSON：
{
 "title":"路线标题",
 "summary":"120 字以内简介",
 "design_notes":"Markdown 设计说明",
 "modules":[{"title":"模块名","summary":"模块说明","objective":"模块产出","why":"为什么现在学","lessons":[{"title":"课时名","objective":"可检验目标"}]}]
}`, a.plan.Topic, a.plan.Goal, a.plan.Level, a.plan.Style, a.plan.DailyMinutes, a.plan.Prerequisites,
		truncateText(string(aj), 5000), truncateText(string(cj), 5000), src, research, revision, lessons)
}

func (a *deepDesignAgent) modulePrompt(an *agentAnalysis, cm *agentConceptMap, mod OutlineModule, critique *agentCritique) string {
	mj, _ := json.Marshal(mod)
	cj, _ := json.Marshal(cm)
	var cores []string
	for _, c := range an.CoreConcepts {
		cores = append(cores, c.Name)
	}
	query := mod.Title
	for _, l := range mod.Lessons {
		query += " " + l.Title
	}
	src := retrieveSource(a.source, query, 5200)
	feedback := ""
	if critique != nil && critiqueBrief(critique) != "" {
		feedback = "\n严格评审意见（本模块也要吸收）：\n" + critiqueBrief(critique)
	}
	return fmt.Sprintf(`为下面这个模块展开完整的教学设计。
学习者：%s（%s，%s，每日 %d 分钟），目标：%s。

模块骨架 JSON：
%s

需求分析中的核心概念：%s
概念图 JSON（节选）：
%s

资料节选：
%s
%s

要求：
1. 保持模块 title/objective/why 与课时数量、顺序；可以细化课时标题，但不要合并或删除课时。
2. 每节课必须包含：
   - objective：可检验目标；
   - why：为什么学、与前后内容关系；
   - key_concepts：2-4 个核心概念；
   - assessment：如何验收；
   - source_refs：资料中的章节名或文件名，不要写 URL；
   - keywords：3-5 个检索关键词。
3. 不要写空泛内容；内容必须能直接教、直接练，并尽量对应资料。
4. 只输出模块 JSON：
{"title":"模块名","summary":"模块说明","objective":"模块产出","why":"为什么现在学","lessons":[{"title":"课时名","objective":"","why":"","key_concepts":[""],"assessment":"","source_refs":[""],"keywords":[""]}]}`,
		a.plan.Topic, a.plan.Level, a.plan.Style, a.plan.DailyMinutes, a.plan.Goal,
		truncateText(string(mj), 4000), strings.Join(cores, "、"), truncateText(string(cj), 4000), src, feedback)
}

func enrichSkeletonModule(m OutlineModule) OutlineModule {
	for i := range m.Lessons {
		l := &m.Lessons[i]
		if l.Why == "" {
			l.Why = l.Objective
		}
		if len(l.KeyConcepts) == 0 {
			l.KeyConcepts = []string{l.Title}
		}
		if l.Assessment == "" {
			l.Assessment = "完成本节练习，并用自己的话复述关键概念与一个例子。"
		}
	}
	return m
}

func cloneOutline(o Outline) Outline {
	out := o
	out.Modules = make([]OutlineModule, len(o.Modules))
	for i, m := range o.Modules {
		out.Modules[i] = m
		out.Modules[i].Lessons = append([]OutlineLesson(nil), m.Lessons...)
	}
	return out
}

func (a *deepDesignAgent) expandAll(ctx context.Context, skeleton Outline, an *agentAnalysis, cm *agentConceptMap, critique *agentCritique, label string) Outline {
	out := cloneOutline(skeleton)
	for i := range skeleton.Modules {
		if a.ledger.Total >= deepDesignBudget {
			for j := i; j < len(out.Modules); j++ {
				out.Modules[j] = enrichSkeletonModule(out.Modules[j])
			}
			a.emit(DesignEvent{Type: "note", Detail: "Token 预算接近上限，剩余模块使用骨架信息。"})
			break
		}
		seq := a.startStep("draft", fmt.Sprintf("%s：展开模块 %d/%d", label, i+1, len(skeleton.Modules)))
		var mod OutlineModule
		tokens, err := a.callJSON(ctx, "deep_draft",
			"你是资深课程设计师，擅长把课程模块展开成可教可练的具体课时。只输出严格合法的 JSON。",
			a.modulePrompt(an, cm, skeleton.Modules[i], critique), &mod, 5000)
		if err != nil {
			a.finishStep(seq, "draft", fmt.Sprintf("%s：展开模块 %d/%d", label, i+1, len(skeleton.Modules)), "failed", err.Error(), tokens)
			out.Modules[i] = enrichSkeletonModule(out.Modules[i])
			continue
		}
		if mod.Title == "" {
			mod.Title = skeleton.Modules[i].Title
		}
		if mod.Summary == "" {
			mod.Summary = skeleton.Modules[i].Summary
		}
		if mod.Objective == "" {
			mod.Objective = skeleton.Modules[i].Objective
		}
		if mod.Why == "" {
			mod.Why = skeleton.Modules[i].Why
		}
		base := enrichSkeletonModule(skeleton.Modules[i])
		if len(mod.Lessons) == 0 {
			mod = base
		} else {
			if len(mod.Lessons) < len(base.Lessons) {
				mod.Lessons = append(mod.Lessons, base.Lessons[len(mod.Lessons):]...)
			}
			if len(mod.Lessons) > len(base.Lessons)+2 {
				mod.Lessons = mod.Lessons[:len(base.Lessons)+2]
			}
		}
		out.Modules[i] = mod
		a.finishStep(seq, "draft", fmt.Sprintf("%s：展开模块 %d/%d", label, i+1, len(skeleton.Modules)), "done",
			fmt.Sprintf("已展开 %d 节课。", len(mod.Lessons)), tokens)
	}
	return out
}

func deepValidate(o Outline, plan *Plan, critique *agentCritique) (Outline, error) {
	o = normalizeOutline(o, plan.Topic)
	total := 0
	for i := range o.Modules {
		total += len(o.Modules[i].Lessons)
	}
	if len(o.Modules) < 4 || total < 10 {
		return o, fmt.Errorf("路线过于单薄（%d 模块 / %d 课时），未达到深度设计要求", len(o.Modules), total)
	}
	for mi := range o.Modules {
		m := &o.Modules[mi]
		if m.Objective == "" {
			m.Objective = m.Summary
			if m.Objective == "" {
				m.Objective = "完成本模块的概念理解与配套练习"
			}
		}
		if m.Why == "" {
			m.Why = "为后续模块提供必要的基础与能力。"
		}
		for li := range m.Lessons {
			l := &m.Lessons[li]
			if l.Why == "" {
				l.Why = l.Objective
			}
			if len(l.KeyConcepts) == 0 {
				l.KeyConcepts = l.Keywords
			}
			if len(l.KeyConcepts) == 0 {
				l.KeyConcepts = []string{l.Title}
			}
			if l.Assessment == "" {
				l.Assessment = "完成本节练习，并用自己的话复述关键概念与一个例子。"
			}
			refs := make([]string, 0, len(l.SourceRefs))
			for _, ref := range l.SourceRefs {
				if strings.Contains(ref, "http://") || strings.Contains(ref, "https://") || strings.Contains(ref, "www.") {
					continue
				}
				refs = append(refs, ref)
			}
			l.SourceRefs = refs
		}
	}
	if strings.TrimSpace(o.DesignNotes) == "" {
		var sb strings.Builder
		sb.WriteString("## 学习策略\n")
		sb.WriteString("按模块递进组织，每个模块先建立概念，再通过练习与项目验收。\n\n")
		sb.WriteString("## 阶段与里程碑\n")
		for i, m := range o.Modules {
			sb.WriteString(fmt.Sprintf("%d. %s：%s\n", i+1, m.Title, m.Objective))
		}
		sb.WriteString("\n## 验收方式\n每节课都有可检验的 assessment，完成练习与复述后再进入下一节。\n")
		if critique != nil && len(critique.Issues) > 0 {
			sb.WriteString("\n## 评审记录\n")
			for _, issue := range critique.Issues {
				sb.WriteString("- [" + issue.Level + "] " + issue.Problem + " → " + issue.Fix + "\n")
			}
		}
		o.DesignNotes = sb.String()
	}
	return o, nil
}

func (a *deepDesignAgent) researchStage(ctx context.Context, an *agentAnalysis) {
	cfg, err := a.s.store.GetSearchSettings(ctx)
	if err != nil || !cfg.Configured() {
		a.finishStep(a.startStep("research", "检查网络检索配置"), "research", "检查网络检索配置", "done", "网络检索未启用，将只使用本地资料。", 0)
		return
	}
	qs := an.ResearchQuestions
	if len(qs) > 4 {
		qs = qs[:4]
	}
	if len(qs) == 0 {
		qs = []string{a.plan.Topic + " 官方文档 教程", a.plan.Topic + " 架构 原理"}
	}
	for _, q := range qs {
		seq := a.startStep("research", "联网研究："+truncateText(q, 50))
		sctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		rs, err := webSearch(sctx, cfg, q, 5)
		cancel()
		if err != nil {
			a.finishStep(seq, "research", "联网研究："+truncateText(q, 50), "failed", err.Error(), 0)
			continue
		}
		seen := map[string]bool{}
		for _, r := range a.research {
			seen[normalizeURL(r.URL)] = true
		}
		added := 0
		for _, r := range rs {
			key := normalizeURL(r.URL)
			if seen[key] {
				continue
			}
			seen[key] = true
			a.research = append(a.research, r)
			added++
		}
		a.finishStep(seq, "research", "联网研究："+truncateText(q, 50), "done",
			fmt.Sprintf("检索到 %d 条新结果。", added), 0)
	}
	// 读取排名靠前的网页，补足细节。
	count := 0
	for _, r := range a.research {
		if count >= 2 {
			break
		}
		already := false
		for _, f := range a.fetched {
			if normalizeURL(f.URL) == normalizeURL(r.URL) {
				already = true
				break
			}
		}
		if already {
			continue
		}
		seq := a.startStep("read", "阅读网页："+truncateText(r.Title, 50))
		fctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		text, err := fetchURLText(fctx, cfg.Proxy, r.URL, 9000)
		cancel()
		if err != nil {
			a.finishStep(seq, "read", "阅读网页："+truncateText(r.Title, 50), "failed", err.Error(), 0)
			continue
		}
		a.fetched = append(a.fetched, fetchedPage{Title: r.Title, URL: r.URL, Text: text})
		a.finishStep(seq, "read", "阅读网页："+truncateText(r.Title, 50), "done",
			fmt.Sprintf("读取 %d 字。", len([]rune(text))), 0)
		count++
	}
	if len(a.research) > 0 {
		if len(a.research) > 12 {
			a.research = a.research[:12]
		}
		_ = a.s.store.ReplaceWebResources(context.Background(), a.planID, a.research)
	}
}

func (a *deepDesignAgent) run(ctx context.Context) (string, error) {
	searchSeq := a.startStep("research", "准备研究资料")
	_ = searchSeq
	initial, researchErr := a.s.researchPlan(ctx, a.plan, a.source)
	if len(initial) > 0 {
		a.research = initial
	}
	detail := fmt.Sprintf("已收集 %d 条网络资料。", len(initial))
	if researchErr != nil {
		detail = "初始检索失败：" + researchErr.Error()
	}
	a.finishStep(searchSeq, "research", "准备研究资料", func() string {
		if researchErr != nil {
			return "failed"
		}
		return "done"
	}(), detail, 0)

	step1 := a.startStep("analysis", "分析主题、学习者差距与目标能力")
	var an agentAnalysis
	tokens, err := a.callJSON(ctx, "deep_analysis",
		"你是资深学习科学家、课程研究员和领域专家。你的任务不是写目录，而是做严谨的领域与学习者分析。只输出严格合法的 JSON，不输出解释或 Markdown。",
		a.analysisPrompt(), &an, 8000)
	if err != nil {
		a.finishStep(step1, "analysis", "分析主题、学习者差距与目标能力", "failed", err.Error(), tokens)
		return "", err
	}
	a.finishStep(step1, "analysis", "分析主题、学习者差距与目标能力", "done", a.analysisDetail(&an), tokens)

	a.researchStage(ctx, &an)

	step2 := a.startStep("model", "构建概念依赖图与学习顺序")
	var cm agentConceptMap
	tokens, err = a.callJSON(ctx, "deep_concept_map",
		"你是领域知识建模专家，擅长把复杂主题拆成有依赖关系的概念图。只输出严格合法的 JSON。",
		a.conceptPrompt(&an), &cm, 7000)
	if err != nil {
		a.finishStep(step2, "model", "构建概念依赖图与学习顺序", "failed", err.Error(), tokens)
		return "", err
	}
	var cmDetail strings.Builder
	cmDetail.WriteString(fmt.Sprintf("共 %d 个核心概念。\n\n### 学习顺序\n", len(cm.Concepts)))
	for i, name := range cm.LearningOrder {
		if i >= 15 {
			break
		}
		cmDetail.WriteString(fmt.Sprintf("%d. %s\n", i+1, name))
	}
	cmDetail.WriteString("\n### 检查点\n")
	for _, c := range cm.Checkpoints {
		cmDetail.WriteString("- " + c + "\n")
	}
	a.finishStep(step2, "model", "构建概念依赖图与学习顺序", "done", cmDetail.String(), tokens)

	step3 := a.startStep("draft", "起草路线骨架与阶段里程碑")
	var skeleton Outline
	tokens, err = a.callJSON(ctx, "deep_draft",
		"你是资深课程设计师，擅长设计有深度、可教可练、循序渐进的课程。本阶段只输出路线骨架。只输出严格合法的 JSON，不输出解释或 Markdown。",
		a.skeletonPrompt(&an, &cm, nil, nil), &skeleton, 5000)
	if err != nil {
		a.finishStep(step3, "draft", "起草路线骨架与阶段里程碑", "failed", err.Error(), tokens)
		return "", err
	}
	if len(skeleton.Modules) < 4 || countLessons(skeleton) < 10 {
		err := fmt.Errorf("路线骨架过于单薄（%d 模块 / %d 课时）", len(skeleton.Modules), countLessons(skeleton))
		a.finishStep(step3, "draft", "起草路线骨架与阶段里程碑", "failed", err.Error(), tokens)
		return "", err
	}
	a.finishStep(step3, "draft", "起草路线骨架与阶段里程碑", "done",
		fmt.Sprintf("骨架：%d 个模块、%d 节课。", len(skeleton.Modules), countLessons(skeleton)), tokens)

	outline := a.expandAll(ctx, skeleton, &an, &cm, nil, "初稿")
	a.emit(DesignEvent{Type: "note", Detail: fmt.Sprintf("初稿展开完成：%d 个模块、%d 节课。", len(outline.Modules), countLessons(outline))})

	step4 := a.startStep("critique", "自我批判：检查深度、顺序与可执行性")
	var critique agentCritique
	critiqueFailed := false
	tokens, err = a.callJSON(ctx, "deep_critique",
		"你是极其严格、挑剔的课程评审专家，专门找出浅显、拼凑、前置混乱、缺少练习、与资料脱节的问题。不要输出思考过程，只输出严格合法的 JSON。",
		a.critiquePrompt(&outline, &cm), &critique, 8000)
	if err != nil {
		critiqueFailed = true
		a.finishStep(step4, "critique", "自我批判：检查深度、顺序与可执行性", "failed", err.Error(), tokens)
		a.emit(DesignEvent{Type: "note", Detail: "自我批判阶段未完成，保留已展开的初稿路线；不影响保存。"})
	} else {
		var critiqueDetail strings.Builder
		critiqueDetail.WriteString(fmt.Sprintf("评分：%d / 100\n结论：%s\n", critique.Score, critique.Verdict))
		if len(critique.Issues) > 0 {
			critiqueDetail.WriteString("\n### 主要问题\n")
			for _, issue := range critique.Issues {
				if issue.Level == "low" {
					continue
				}
				critiqueDetail.WriteString(fmt.Sprintf("- [%s] %s：%s\n  修复：%s\n", issue.Level, issue.Area, issue.Problem, issue.Fix))
			}
		}
		if len(critique.MissingConcepts) > 0 {
			critiqueDetail.WriteString("\n### 遗漏概念\n- " + strings.Join(critique.MissingConcepts, "、") + "\n")
		}
		a.finishStep(step4, "critique", "自我批判：检查深度、顺序与可执行性", "done", critiqueDetail.String(), tokens)
	}

	needRevise := !critiqueFailed && (critique.Verdict != "pass" || critique.Score < 85)
	for _, issue := range critique.Issues {
		if issue.Level == "high" || issue.Level == "medium" {
			needRevise = true
		}
	}
	if critiqueFailed {
		a.emit(DesignEvent{Type: "note", Detail: "跳过修订阶段，直接校验并保存初稿。"})
	} else if needRevise {
		step5 := a.startStep("revise", "根据评审意见重写骨架")
		var revisedSkeleton Outline
		tokens, err = a.callJSON(ctx, "deep_revise",
			"你是资深课程设计师。你必须认真吸收评审意见，修复结构、前置顺序与概念缺口。本阶段只输出路线骨架。只输出严格合法的 JSON。",
			a.skeletonPrompt(&an, &cm, &critique, &skeleton), &revisedSkeleton, 5000)
		if err != nil {
			a.finishStep(step5, "revise", "根据评审意见重写骨架", "failed", err.Error(), tokens)
			a.emit(DesignEvent{Type: "note", Detail: "修订骨架失败，保留初稿版本。"})
		} else {
			a.finishStep(step5, "revise", "根据评审意见重写骨架", "done",
				fmt.Sprintf("修订骨架：%d 个模块、%d 节课。", len(revisedSkeleton.Modules), countLessons(revisedSkeleton)), tokens)
			outline = a.expandAll(ctx, revisedSkeleton, &an, &cm, &critique, "修订")
			a.emit(DesignEvent{Type: "note", Detail: fmt.Sprintf("修订版展开完成：%d 个模块、%d 节课。", len(outline.Modules), countLessons(outline))})
		}
	} else {
		a.finishStep(a.startStep("revise", "评审通过"), "revise", "评审通过", "done", "评审认为路线已达到深度要求。", 0)
	}

	step6 := a.startStep("validate", "校验路线完整性与资料依据")
	validated, err := deepValidate(outline, a.plan, &critique)
	if err != nil {
		a.finishStep(step6, "validate", "校验路线完整性与资料依据", "failed", err.Error(), 0)
		return "", err
	}
	if err := a.s.store.SaveOutline(ctx, a.planID, validated); err != nil {
		a.finishStep(step6, "validate", "校验路线完整性与资料依据", "failed", err.Error(), 0)
		return "", err
	}
	if err := a.s.store.SetPlanDesign(ctx, a.userID, a.planID, a.runID, validated.DesignNotes); err != nil {
		a.finishStep(step6, "validate", "校验路线完整性与资料依据", "failed", err.Error(), 0)
		return "", err
	}
	a.finishStep(step6, "validate", "校验路线完整性与资料依据", "done",
		fmt.Sprintf("校验通过：%d 个模块、%d 节课；每节课都包含目标、原因、关键概念与验收方式。",
			len(validated.Modules), countLessons(validated)), 0)
	return validated.DesignNotes, nil
}

func countLessons(o Outline) int {
	n := 0
	for _, m := range o.Modules {
		n += len(m.Lessons)
	}
	return n
}
