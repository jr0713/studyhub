package main

import (
	"context"
	"sort"
	"strings"
)

type resourceSeed struct {
	Title       string
	URL         string
	Provider    string
	Kind        string
	Description string
	Language    string
	Level       string
	Style       string
	Tags        string
}

// 精选资源库：只收录长期稳定、公开可访问的网站与课程。
var resourceSeeds = []resourceSeed{
	{"freeCodeCamp 中文", "https://www.freecodecamp.org/chinese/", "freeCodeCamp", "课程", "免费交互式编程课程，覆盖 Web、Python、数据分析等方向，边写边学。", "中文", "入门", "应用", "编程,python,javascript,前端,后端,web,应用,programming,web development"},
	{"MDN Web Docs", "https://developer.mozilla.org/zh-CN/", "Mozilla", "文档", "Web 技术的权威文档与教程，查 HTML、CSS、JavaScript 首选。", "中文", "通用", "应用", "前端,web,javascript,html,css,编程"},
	{"Python 官方教程", "https://docs.python.org/zh-cn/3/tutorial/", "Python", "文档", "Python 官方入门教程，示例准确，适合配合练习使用。", "中文", "入门", "原理,应用", "python,编程,语法"},
	{"CS50 计算机科学导论", "https://cs50.harvard.edu/x/", "Harvard", "课程", "哈佛大学计算机科学入门课，讲清底层原理与编程思维。", "英文", "入门", "原理", "计算机,编程,算法,cs,原理,computer science,programming"},
	{"The Odin Project", "https://www.theodinproject.com/", "The Odin Project", "课程", "开源全栈 Web 开发学习路径，以项目驱动。", "英文", "入门", "应用", "web,前端,后端,javascript,编程,项目"},
	{"Exercism", "https://exercism.org/", "Exercism", "练习", "多语言编程练习平台，可提交代码并获得反馈。", "英文", "入门", "应用", "编程,练习,python,javascript,go"},
	{"LeetCode 中国", "https://leetcode.cn/", "LeetCode", "练习", "算法与数据结构题库，适合面试与进阶训练。", "中文", "进阶", "应用", "算法,数据结构,编程,面试,练习"},
	{"VisuAlgo", "https://visualgo.net/zh", "VisuAlgo", "工具", "数据结构与算法可视化，帮助理解执行过程。", "中文", "入门", "原理", "算法,数据结构,可视化,原理"},
	{"Pro Git 中文版", "https://git-scm.com/book/zh/v2", "Git", "文档", "Git 官方推荐教程，从基础到分支模型。", "中文", "入门", "应用", "git,版本控制,编程,工具"},
	{"Go 官方交互教程", "https://go.dev/tour/", "Go", "文档", "Go 语言官方交互式教程，从语法到并发。", "中文/英文", "入门", "原理,应用", "go,golang,编程,后端,语法,教程"},
	{"Go 官方文档", "https://go.dev/doc/", "Go", "文档", "Go 语言官方文档、规范与指南。", "英文", "进阶", "原理,应用", "go,golang,编程,后端,文档"},
	{"Go by Example", "https://gobyexample.com/", "Go by Example", "文档", "用可运行示例学习 Go 常用写法。", "英文", "入门", "应用", "go,golang,编程,示例,代码"},
	{"Next.js 文档", "https://nextjs.org/docs", "Vercel", "文档", "Next.js 官方文档，含 App Router 与部署。", "英文", "进阶", "应用", "next.js,nextjs,react,前端,web,编程"},
	{"React 官方教程", "https://react.dev/learn", "React", "文档", "React 官方交互教程，组件与状态管理。", "中文/英文", "入门", "原理,应用", "react,前端,javascript,web,编程"},
	{"TypeScript 文档", "https://www.typescriptlang.org/docs/", "Microsoft", "文档", "TypeScript 官方手册与示例。", "英文", "进阶", "应用", "typescript,javascript,前端,编程"},
	{"PostgreSQL 官方文档", "https://www.postgresql.org/docs/", "PostgreSQL", "文档", "PostgreSQL 官方文档，覆盖 SQL、索引、事务与运维。", "英文", "进阶", "原理,应用", "postgresql,数据库,sql,后端,运维"},
	{"Docker 文档", "https://docs.docker.com/", "Docker", "文档", "Docker 官方文档与入门指南。", "英文", "入门", "应用", "docker,容器,部署,运维,后端"},
	{"GitHub Docs", "https://docs.github.com/", "GitHub", "文档", "GitHub 使用与协作文档。", "中文/英文", "入门", "应用", "github,git,协作,版本控制"},
	{"SQLBolt", "https://sqlbolt.com/", "SQLBolt", "练习", "交互式 SQL 教程，边查边练。", "英文", "入门", "应用", "sql,数据库,编程,练习"},
	{"Linux Journey", "https://linuxjourney.com/", "Linux Journey", "课程", "Linux 命令与系统基础入门。", "英文", "入门", "应用", "linux,操作系统,运维,命令"},
	{"Khan Academy 中文", "https://zh.khanacademy.org/", "Khan Academy", "课程", "数学、科学、经济等免费系统课程，讲解循序渐进。", "中文", "入门", "原理", "数学,科学,物理,化学,生物,经济,原理,math,science,physics,chemistry,biology"},
	{"3Blue1Brown", "https://www.3blue1brown.com/", "3Blue1Brown", "视频", "用动画讲数学直觉，线性代数、微积分、神经网络尤其出色。", "英文/中文", "进阶", "原理", "数学,微积分,线性代数,概率,可视化,神经网络,原理,math,calculus,linear algebra"},
	{"MIT OpenCourseWare", "https://ocw.mit.edu/", "MIT", "课程", "麻省理工开放课程，覆盖数学、物理、工程与计算机。", "英文", "进阶", "原理", "数学,物理,计算机,工程,科学,原理"},
	{"Paul's Online Math Notes", "https://tutorial.math.lamar.edu/", "Lamar University", "文档", "微积分、代数、微分方程讲义，例题丰富。", "英文", "进阶", "原理", "数学,微积分,代数,线性代数,原理"},
	{"Brilliant", "https://brilliant.org/", "Brilliant", "练习", "数学、逻辑与科学的互动式学习。", "英文", "入门", "原理,应用", "数学,科学,逻辑,练习"},
	{"Desmos", "https://www.desmos.com/", "Desmos", "工具", "函数绘图与计算工具，理解函数与图像关系。", "中文/英文", "通用", "应用", "数学,函数,工具,可视化"},
	{"PhET 互动模拟", "https://phet.colorado.edu/zh_CN/", "University of Colorado", "工具", "物理、化学、生物、地球科学的交互式模拟实验。", "中文", "入门", "应用", "物理,化学,生物,科学,模拟,实验"},
	{"HyperPhysics", "http://hyperphysics.phy-astr.gsu.edu/hbase/hframe.html", "Georgia State University", "文档", "以概念图组织的物理知识库，适合查漏补缺。", "英文", "进阶", "原理", "物理,科学,原理,概念图"},
	{"Chemistry LibreTexts", "https://chem.libretexts.org/", "LibreTexts", "文档", "开放化学教材，从基础到进阶。", "英文", "进阶", "原理", "化学,科学,原理"},
	{"中国大学MOOC", "https://www.icourse163.org/", "网易", "课程", "国内高校课程平台，覆盖数学、计算机、经济、历史等。", "中文", "通用", "通用", "通用,大学,课程,数学,计算机,经济,历史"},
	{"Coursera", "https://www.coursera.org/", "Coursera", "课程", "全球高校与企业课程，可旁听大量课程。", "多语言", "通用", "通用", "通用,课程,计算机,数据,商业,语言"},
	{"edX", "https://www.edx.org/", "edX", "课程", "全球高校在线课程平台。", "多语言", "通用", "原理", "通用,课程,计算机,科学,工程"},
	{"Yale Open Courses", "https://oyc.yale.edu/", "Yale", "课程", "耶鲁大学人文社科公开课。", "英文", "进阶", "原理", "历史,哲学,文学,政治,心理,人文,原理"},
	{"Project Gutenberg", "https://www.gutenberg.org/", "Project Gutenberg", "文档", "公版电子书库，适合文学与历史阅读。", "多语言", "通用", "原理", "文学,阅读,历史,人文"},
	{"古诗文网", "https://www.gushiwen.cn/", "古诗文网", "文档", "古诗文原文、注释与赏析。", "中文", "通用", "原理", "语文,古诗文,文学,历史"},
	{"中国哲学书电子化计划", "https://ctext.org/zh", "ctext.org", "文档", "古籍原文检索与对照阅读。", "中文", "进阶", "原理", "哲学,历史,古文,人文"},
	{"Duolingo", "https://www.duolingo.com/", "Duolingo", "工具", "游戏化语言学习，适合建立每日习惯。", "多语言", "入门", "应用", "语言,英语,日语,韩语,法语,德语,西班牙语,单词,练习,language,english,japanese,korean,french,german,spanish"},
	{"BBC Learning English", "https://www.bbc.co.uk/learningenglish/", "BBC", "课程", "英语听说读写材料，含新闻与情景对话。", "英文", "入门", "应用", "英语,听力,口语,语言"},
	{"British Council LearnEnglish", "https://learnenglish.britishcouncil.org/", "British Council", "课程", "英语语法、词汇、听力与阅读练习。", "英文", "入门", "通用", "英语,语法,听力,阅读,语言"},
	{"Anki", "https://apps.ankiweb.net/", "Anki", "工具", "间隔重复记忆卡片，适合单词、概念与考试复习。", "多语言", "通用", "应用", "通用,记忆,复习,单词,语言,工具"},
	{"Tofugu", "https://www.tofugu.com/", "Tofugu", "文档", "日语学习方法与语法讲解，适合入门规划。", "英文", "入门", "应用", "日语,语言,学习"},
	{"NHK Easy News", "https://www3.nhk.or.jp/news/easy/", "NHK", "文档", "日语简易新闻，带注音，适合阅读与听力。", "日语", "入门", "应用", "日语,阅读,听力,语言"},
	{"动手学深度学习", "https://zh.d2l.ai/", "D2L", "文档", "深度学习教材与可运行代码，理论与实战结合。", "中文", "进阶", "原理,应用", "机器学习,深度学习,ai,python,数学,原理,代码,machine learning,deep learning"},
	{"Google 机器学习速成课程", "https://developers.google.com/machine-learning/crash-course?hl=zh-cn", "Google", "课程", "机器学习核心概念与练习，偏应用。", "中文", "入门", "应用", "机器学习,ai,数据,应用,machine learning,data"},
	{"fast.ai", "https://www.fast.ai/", "fast.ai", "课程", "自顶向下的深度学习课程，先跑通再理解。", "英文", "进阶", "应用", "机器学习,深度学习,ai,python,应用,machine learning,deep learning"},
	{"Hugging Face Learn", "https://huggingface.co/learn", "Hugging Face", "课程", "大模型、NLP 与扩散模型的实战课程。", "英文", "进阶", "应用", "机器学习,nlp,大模型,ai,应用,machine learning,llm"},
	{"scikit-learn 文档", "https://scikit-learn.org/stable/", "scikit-learn", "文档", "经典机器学习库的官方文档与示例。", "英文", "进阶", "应用", "机器学习,数据科学,python,sklearn,machine learning,data science"},
	{"PyTorch Tutorials", "https://pytorch.org/tutorials/", "PyTorch", "文档", "深度学习框架官方教程。", "英文", "进阶", "应用", "深度学习,pytorch,ai,python,deep learning"},
	{"Kaggle Learn", "https://www.kaggle.com/learn", "Kaggle", "课程", "数据科学与机器学习微课程，带练习与数据集。", "英文", "入门", "应用", "数据科学,机器学习,python,数据分析,练习,data science,machine learning"},
	{"Cambridge in Colour", "https://www.cambridgeincolour.com/", "Cambridge in Colour", "文档", "摄影技术、曝光与构图教程。", "英文", "入门", "原理,应用", "摄影,构图,相机,艺术"},
	{"Canva Design School", "https://www.canva.com/designschool/", "Canva", "课程", "设计基础、排版与视觉表达。", "多语言", "入门", "应用", "设计,排版,视觉,艺术,应用"},
	{"musictheory.net", "https://www.musictheory.net/", "musictheory.net", "工具", "乐理基础与交互练习。", "英文", "入门", "原理", "音乐,乐理,钢琴,吉他,艺术"},
	{"JustinGuitar", "https://www.justinguitar.com/", "JustinGuitar", "课程", "免费吉他课程，从和弦到完整曲目。", "英文", "入门", "应用", "吉他,音乐,乐器,应用"},
	{"UNC Writing Center", "https://writingcenter.unc.edu/tips-and-tools/", "UNC", "文档", "学术写作、论证与修改技巧。", "英文", "进阶", "原理", "写作,论文,学术,表达"},
	{"Toastmasters", "https://www.toastmasters.org/", "Toastmasters", "社区", "演讲与沟通训练体系，可查找本地俱乐部。", "英文", "通用", "应用", "演讲,沟通,表达,应用"},
	{"Nerd Fitness", "https://www.nerdfitness.com/", "Nerd Fitness", "课程", "面向初学者的健身与习惯养成内容。", "英文", "入门", "应用", "健身,运动,健康,应用"},
	{"中国教育考试网", "https://www.neea.edu.cn/", "NEEA", "文档", "国内考试信息、大纲与报名入口。", "中文", "通用", "通用", "考试,备考,证书,通用"},
}

func (s *Store) seedResources(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, r := range resourceSeeds {
		if _, err := tx.Exec(ctx, `
			INSERT INTO resources (title, url, provider, kind, description, language, level, style, tags)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (url) DO UPDATE SET
			  title = EXCLUDED.title, provider = EXCLUDED.provider, kind = EXCLUDED.kind,
			  description = EXCLUDED.description, language = EXCLUDED.language,
			  level = EXCLUDED.level, style = EXCLUDED.style, tags = EXCLUDED.tags`,
			r.Title, r.URL, r.Provider, r.Kind, r.Description, r.Language, r.Level, r.Style, r.Tags,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *Store) ListResources(ctx context.Context) ([]Resource, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, title, url, provider, kind, description, language, level, style, tags
		 FROM resources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Resource{}
	for rows.Next() {
		var r Resource
		var tags string
		if err := rows.Scan(&r.ID, &r.Title, &r.URL, &r.Provider, &r.Kind, &r.Description,
			&r.Language, &r.Level, &r.Style, &tags); err != nil {
			return nil, err
		}
		r.Tags = splitTags(tags)
		out = append(out, r)
	}
	return out, rows.Err()
}

var genericResourceTag = map[string]bool{
	"学习": true, "入门": true, "进阶": true, "原理": true, "应用": true,
	"练习": true, "代码": true, "项目": true, "工具": true, "基础": true,
	"课程": true, "文档": true, "视频": true, "社区": true, "语言": true,
	"大学": true, "示例": true, "语法": true, "教程": true, "部署": true,
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}

func isASCIIString(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 128 {
			return false
		}
	}
	return true
}

// containsResourceTerm 对英文标签要求词边界，避免 sql 命中 postgresql、go 命中 google。
func containsResourceTerm(hay, term string) bool {
	if !isASCIIString(term) {
		return strings.Contains(hay, term)
	}
	idx := 0
	for {
		i := strings.Index(hay[idx:], term)
		if i < 0 {
			return false
		}
		pos := idx + i
		end := pos + len(term)
		beforeOK := pos == 0 || !isASCIIWordByte(hay[pos-1])
		afterOK := end == len(hay) || !isASCIIWordByte(hay[end])
		if beforeOK && afterOK {
			return true
		}
		idx = pos + 1
	}
}

func splitTags(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// matchResources 根据计划/课时的主题、关键词与学习风格给精选资源打分。
func matchResources(plan Plan, moduleTitle string, lesson *Lesson, modules []Module, resources []Resource, limit int) []Resource {
	var sb strings.Builder
	sb.WriteString(plan.Topic)
	sb.WriteString(" ")
	sb.WriteString(plan.Goal)
	sb.WriteString(" ")
	sb.WriteString(plan.Prerequisites)
	sb.WriteString(" ")
	sb.WriteString(plan.Level)
	if lesson != nil {
		sb.WriteString(" ")
		sb.WriteString(lesson.Title)
		sb.WriteString(" ")
		sb.WriteString(lesson.Objective)
		sb.WriteString(" ")
		sb.WriteString(lesson.Keywords)
		sb.WriteString(" ")
		sb.WriteString(moduleTitle)
	} else {
		for _, m := range modules {
			sb.WriteString(" ")
			sb.WriteString(m.Title)
			sb.WriteString(" ")
			sb.WriteString(m.Summary)
			for _, l := range m.Lessons {
				sb.WriteString(" ")
				sb.WriteString(l.Title)
				sb.WriteString(" ")
				sb.WriteString(l.Objective)
				sb.WriteString(" ")
				sb.WriteString(l.Keywords)
			}
		}
	}
	hay := strings.ToLower(sb.String())

	type scored struct {
		res   Resource
		score int
	}
	list := make([]scored, 0, len(resources))
	for _, r := range resources {
		score := 0
		for _, tag := range r.Tags {
			t := strings.ToLower(strings.TrimSpace(tag))
			if t == "" {
				continue
			}
			if t == "通用" {
				score++
				continue
			}
			if genericResourceTag[t] {
				continue
			}
			if containsResourceTerm(hay, t) {
				score += 4 + len([]rune(t))
			}
		}
		if plan.Style != "" && r.Style != "通用" && strings.Contains(r.Style, plan.Style) {
			score += 2
		}
		if plan.Level != "" && r.Level != "通用" && strings.Contains(r.Level, plan.Level) {
			score++
		}
		if score > 0 {
			list = append(list, scored{res: r, score: score})
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].score == list[j].score {
			return list[i].res.ID < list[j].res.ID
		}
		return list[i].score > list[j].score
	})
	out := make([]Resource, 0, limit)
	seen := map[int64]bool{}
	for _, item := range list {
		if len(out) >= limit {
			return out
		}
		out = append(out, item.res)
		seen[item.res.ID] = true
	}
	// 兜底：没有足够匹配时补充通用学习资源
	for _, r := range resources {
		if len(out) >= limit {
			break
		}
		if seen[r.ID] {
			continue
		}
		for _, tag := range r.Tags {
			if tag == "通用" {
				out = append(out, r)
				seen[r.ID] = true
				break
			}
		}
	}
	return out
}
