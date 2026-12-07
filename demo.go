package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func contextWithTimeout(ctx context.Context, seconds int) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, time.Duration(seconds)*time.Second)
}

// demoOutline 在未配置 AI 时提供一份可执行的学习大纲；
// 若有参考资料，优先按资料中的 Markdown 章节生成骨架。
func demoOutline(plan *Plan, source string) Outline {
	if o, ok := sourceOutline(plan, source); ok {
		return o
	}
	topic := plan.Topic
	styleText := "理论与实践交替"
	if plan.Style == "原理优先" {
		styleText = "偏重原理与推导"
	} else if plan.Style == "应用优先" {
		styleText = "偏重动手与应用"
	}
	o := Outline{
		Title:   topic,
		Summary: fmt.Sprintf("一份围绕「%s」的通用学习路径：%s，先建立框架，再逐层深入，最后通过练习与复盘巩固。", topic, styleText),
	}
	add := func(title, summary string, lessons ...OutlineLesson) {
		o.Modules = append(o.Modules, OutlineModule{Title: title, Summary: summary, Lessons: lessons})
	}
	if plan.PrereqMode == "auto" && strings.TrimSpace(plan.Prerequisites) != "" {
		add("前置补强", "先补齐影响后续学习的最小前置知识。",
			OutlineLesson{Title: "前置知识盘点：我缺什么", Objective: "列出已掌握、模糊和完全陌生的前置知识，形成最小补强清单。", Keywords: []string{"前置知识", "自测"}},
			OutlineLesson{Title: "补齐最小必要基础", Objective: "只补后续学习真正用得到的前置知识，避免在无关内容上耗时。", Keywords: []string{"基础", "补强"}},
		)
	}
	add("认识「"+topic+"」", "建立整体地图，弄清术语与起点。",
		OutlineLesson{Title: "我为什么要学：目标与验收标准", Objective: "写下 1-2 个具体、可验证的学习目标，并说明怎样算学会。"},
		OutlineLesson{Title: "核心术语与知识地图", Objective: "能用自己的话解释该主题的 5 个核心术语，并画出它们的关系。"},
		OutlineLesson{Title: "起点自测：我已经知道什么", Objective: "列出已知、模糊和完全陌生的部分，形成个人薄弱点清单。"},
	)
	add("基础概念与原理", "把地基打牢，理解“为什么”。",
		OutlineLesson{Title: "最关键的 5 个概念", Objective: "能举例说明每一概念，并区分容易混淆的概念。"},
		OutlineLesson{Title: "概念之间的关系", Objective: "用一张图或一段话串起核心概念之间的因果与层级关系。"},
		OutlineLesson{Title: "常见误解与澄清", Objective: "识别 3 个常见误区，并说明正确的理解方式。"},
	)
	add("核心方法与刻意练习", "从看懂到会做。",
		OutlineLesson{Title: "方法拆解：从示例到步骤", Objective: "把一个典型示例拆成可重复执行的步骤。"},
		OutlineLesson{Title: "刻意练习一：基础题", Objective: "完成一组基础练习，正确率达到 80% 以上并记录错因。"},
		OutlineLesson{Title: "刻意练习二：变式与综合题", Objective: "在条件变化时仍能选择正确方法，并解释选择理由。"},
	)
	add("综合应用与迁移", "把知识用到真实问题里。",
		OutlineLesson{Title: "用「" + topic + "」解决一个真实问题", Objective: "独立完成一个贴近实际的小项目或案例，并复盘过程。"},
		OutlineLesson{Title: "跨场景迁移练习", Objective: "把所学方法迁移到一个陌生场景，说明哪些前提仍然成立。"},
	)
	add("复盘、巩固与下一步", "把短期记忆变成长期能力。",
		OutlineLesson{Title: "错题与薄弱点复盘", Objective: "整理错题与卡点，形成可执行的补强清单。"},
		OutlineLesson{Title: "制定下一阶段计划", Objective: "根据复盘结果，规划下一阶段的学习重点与检验方式。"},
	)
	return o
}

func demoTutorReply(lesson *Lesson, plan *Plan) string {
	return fmt.Sprintf(`当前还没有配置 AI 模型，所以我还不能针对这节课做真正的答疑。你可以在「设置 → AI 模型」中填入 OpenAI 兼容或 Anthropic 接口信息，配置后我就能结合讲义回答你的问题。

在那之前，建议先用三步自学本节：

1. **复述目标**：本节要你做到「%s」。合上讲义，用自己的话讲一遍。
2. **定位卡点**：写下最没把握的一个具体问题，而不是笼统地说“没看懂”。
3. **举例检验**：为「%s」准备一个自己的例子，说明输入、过程与结果。

配置好模型后，把你在第 2 步写下的问题发给我，我们接着讨论。`, lesson.Objective, plan.Topic)
}

func demoLessonContent(plan *Plan, moduleTitle string, lesson *Lesson, source string) string {
	topic := plan.Topic
	styleAdvice := "理论与实践交替：先理解核心概念，再通过例子和练习检验。"
	if plan.Style == "原理优先" {
		styleAdvice = "你选择的是原理优先：遇到结论时，多问一句“为什么成立”，尝试自己推导或找反例。"
	} else if plan.Style == "应用优先" {
		styleAdvice = "你选择的是应用优先：不必等所有原理都清楚，先把最小例子跑起来，再回头补理论。"
	}
	prereq := strings.TrimSpace(plan.Prerequisites)
	prereqLine := ""
	if prereq != "" {
		prereqLine = fmt.Sprintf("\n> 你填写的前置知识：%s。如果发现自己卡在前置内容上，先回到「前置补强」模块，不要硬撑。\n", prereq)
	}
	sourceBlock := ""
	if ex := retrieveSource(source, lesson.Title+" "+lesson.Objective+" "+lesson.Keywords+" "+moduleTitle, 1800); ex != "" {
		sourceBlock = fmt.Sprintf("\n## 资料节选\n以下内容摘自你提供的资料，建议对照阅读；配置 AI 后，讲义会直接围绕这些内容展开。\n\n%s\n", quoteLines(ex))
	}
	return fmt.Sprintf(`> 这是一份由 StudyHub 生成的通用学习框架。当前尚未配置 AI 模型，内容不会针对「%s」自动展开；在「设置」中配置模型后，可重新生成本节专属讲义。

## 本节目标
%s

## 为什么重要
这一节属于模块「%s」。它的作用不是孤立地记住一个定义，而是为后面的练习和项目提供可复用的理解。学完后，你应该能把它与整门课程的目标「%s」联系起来。

## 核心概念与框架
先用 3 分钟回答三个问题，并写下来：

1. 关于「%s」，我现在能说清楚什么？
2. 我卡在哪里？是术语不懂、原理不清，还是不会应用？
3. 学完这一节，我希望能做到哪一件具体的事？

%s
%s

## 分步讲解

### 1. 定位知识边界
把本节主题拆成 3-5 个关键词，逐个判断：**熟悉 / 模糊 / 陌生**。模糊和陌生的部分就是本节重点。

### 2. 用自己的话解释
合上资料，尝试用 3 句话向一个完全不懂的人解释本节主题。写不出来或写得卡顿的地方，就是理解的裂缝。

### 3. 与已有知识建立联系
问自己：这个概念和我已经会的东西有什么相似之处？它能解决哪一类问题？把它放进一个更大的框架里，记忆会更牢。

### 4. 做一次最小练习
不要等“全部看懂”再练习。先完成一个最小任务，用结果检验理解，而不是用“感觉懂了”欺骗自己。

## 完整示例
为「%s」准备一个自己的小例子，按下面结构写下来：

- **输入 / 起点**：问题或素材是什么？
- **过程**：你用了本节哪个方法？每一步为什么这样做？
- **结果**：结果是否符合预期？
- **反例**：把某个条件改掉，结果会怎样？

> 示例不必复杂，但必须完整。能独立走完一遍，比看十个别人的例子更有用。

## 动手练习
1. 用 100 字复述本节最重要的一个概念，不能照抄原文。
2. 找出一个本节方法不适用或会失效的场景，并说明原因。
3. 把本节内容讲给一个外行听，记录他提出的第一个问题。

提示：卡住时先回到“本节目标”，确认自己是在解决哪个问题，而不是漫无目的地查资料。

## 常见误区
- **收藏等于学会**：看过、划线、收藏都不等于掌握，能复述和能应用才算。
- **只看不练**：练习不是验证，而是学习本身；错误暴露得越早越好。
- **追求一次学完**：分散学习 + 主动回忆，比一次性长时间阅读更有效。

## 小结
- 本节的目标是：%s
- 学习方式建议：%s
- 下一步：完成上面的练习，把最没把握的一点带入 AI 辅导或复习。

## 自测清单
- [ ] 我能用一句话说明本节在整门课程中的作用
- [ ] 我能不看书解释本节最关键的概念
- [ ] 我能独立完成一个最小示例
- [ ] 我知道自己还有哪个疑问没有解决

## 延伸阅读方向
在页面下方的「推荐资源」中，可以按本节关键词寻找官方文档、公开课或可视化材料。建议优先选择能配合练习的资源，而不是只看视频。
`, topic, lesson.Objective, moduleTitle, plan.Goal, topic, prereqLine, sourceBlock, topic, lesson.Objective, styleAdvice)
}
