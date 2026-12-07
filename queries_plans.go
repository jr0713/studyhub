package main

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

type Outline struct {
	Title       string          `json:"title"`
	Summary     string          `json:"summary"`
	DesignNotes string          `json:"design_notes"`
	Modules     []OutlineModule `json:"modules"`
}

type OutlineModule struct {
	Title     string          `json:"title"`
	Summary   string          `json:"summary"`
	Objective string          `json:"objective"`
	Why       string          `json:"why"`
	Lessons   []OutlineLesson `json:"lessons"`
}

type OutlineLesson struct {
	Title       string   `json:"title"`
	Objective   string   `json:"objective"`
	Why         string   `json:"why"`
	KeyConcepts []string `json:"key_concepts"`
	Assessment  string   `json:"assessment"`
	SourceRefs  []string `json:"source_refs"`
	Keywords    []string `json:"keywords"`
}

const planSelect = `
SELECT p.id, p.user_id, p.topic, p.goal, p.level, p.style, p.prereq_mode, p.prerequisites,
       length(p.source_text) + length(p.folder_text),
       left(concat_ws(E'\n\n', NULLIF(p.source_text, ''), NULLIF(p.folder_text, '')), 220),
       p.source_path, length(p.folder_text), p.folder_files,
       p.design_notes, p.design_run_id,
       p.daily_minutes, p.summary, p.status, p.created_at,
       (SELECT count(*) FROM lessons l WHERE l.plan_id = p.id) AS total_lessons,
       (SELECT count(*) FROM lessons l WHERE l.plan_id = p.id AND l.status = 'done') AS done_lessons,
       COALESCE((SELECT sum(u.total_tokens) FROM llm_usage u WHERE u.plan_id = p.id), 0) AS usage_tokens
FROM plans p`

func scanPlan(row pgx.Row) (*Plan, error) {
	var p Plan
	err := row.Scan(&p.ID, &p.UserID, &p.Topic, &p.Goal, &p.Level, &p.Style, &p.PrereqMode, &p.Prerequisites,
		&p.SourceChars, &p.SourcePreview, &p.SourcePath, &p.FolderChars, &p.FolderFiles,
		&p.DesignNotes, &p.DesignRunID,
		&p.DailyMinutes, &p.Summary, &p.Status, &p.CreatedAt, &p.TotalLessons, &p.DoneLessons, &p.UsageTokens)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) ListPlans(ctx context.Context, userID int64) ([]Plan, error) {
	rows, err := s.pool.Query(ctx, planSelect+`
		WHERE p.user_id = $1 AND p.status <> 'archived'
		ORDER BY (p.status = 'active') DESC, p.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := []Plan{}
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, *p)
	}
	return plans, rows.Err()
}

func (s *Store) GetPlan(ctx context.Context, userID, planID int64) (*Plan, error) {
	return scanPlan(s.pool.QueryRow(ctx, planSelect+` WHERE p.id = $1 AND p.user_id = $2`, planID, userID))
}

func (s *Store) CreatePlan(ctx context.Context, userID int64, in PlanInput) (*Plan, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO plans (user_id, topic, goal, level, style, prereq_mode, prerequisites,
		                    source_text, source_path, folder_text, folder_files, daily_minutes)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
		userID, in.Topic, in.Goal, in.Level, in.Style, in.PrereqMode, in.Prerequisites,
		in.SourceText, in.SourcePath, in.FolderText, in.FolderFiles, in.DailyMinutes,
	).Scan(&id)
	if err != nil {
		return nil, err
	}
	return s.GetPlan(ctx, userID, id)
}

func (s *Store) GetPlanSourceDoc(ctx context.Context, userID, planID int64) (source, folder, path string, files int, err error) {
	err = s.pool.QueryRow(ctx,
		`SELECT source_text, folder_text, source_path, folder_files
		 FROM plans WHERE id = $1 AND user_id = $2`, planID, userID).
		Scan(&source, &folder, &path, &files)
	return
}

func (s *Store) GetPlanSource(ctx context.Context, userID, planID int64) (string, error) {
	source, folder, _, _, err := s.GetPlanSourceDoc(ctx, userID, planID)
	if err != nil {
		return "", err
	}
	return combineSource(source, folder), nil
}

func combineSource(source, folder string) string {
	source = strings.TrimSpace(source)
	folder = strings.TrimSpace(folder)
	switch {
	case source == "":
		return folder
	case folder == "":
		return source
	default:
		return source + "\n\n" + folder
	}
}

func (s *Store) UpdatePlan(ctx context.Context, userID, planID int64, in PlanInput) (*Plan, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE plans SET topic=$3, goal=$4, level=$5, style=$6, prereq_mode=$7,
		                 prerequisites=$8, source_text=$9, source_path=$10, folder_text=$11,
		                 folder_files=$12, daily_minutes=$13, updated_at=now()
		WHERE id=$1 AND user_id=$2`,
		planID, userID, in.Topic, in.Goal, in.Level, in.Style, in.PrereqMode, in.Prerequisites,
		in.SourceText, in.SourcePath, in.FolderText, in.FolderFiles, in.DailyMinutes)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, pgx.ErrNoRows
	}
	return s.GetPlan(ctx, userID, planID)
}

func (s *Store) DeletePlan(ctx context.Context, userID, planID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `DELETE FROM plans WHERE id = $1 AND user_id = $2`, planID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	if _, err := tx.Exec(ctx, `DELETE FROM activity WHERE plan_id = $1 AND user_id = $2`, planID, userID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) UpdatePlanSummary(ctx context.Context, planID int64, summary string) error {
	_, err := s.pool.Exec(ctx, `UPDATE plans SET summary = $2, updated_at = now() WHERE id = $1`, planID, summary)
	return err
}

func (s *Store) GetPlanDetail(ctx context.Context, userID, planID int64) (*PlanDetail, error) {
	plan, err := s.GetPlan(ctx, userID, planID)
	if err != nil {
		return nil, err
	}
	detail := &PlanDetail{Plan: *plan, Modules: []Module{}}

	modRows, err := s.pool.Query(ctx,
		`SELECT id, plan_id, position, title, summary, objective, why
		 FROM modules WHERE plan_id = $1 ORDER BY position`, planID)
	if err != nil {
		return nil, err
	}
	defer modRows.Close()
	index := map[int64]int{}
	for modRows.Next() {
		var m Module
		if err := modRows.Scan(&m.ID, &m.PlanID, &m.Position, &m.Title, &m.Summary, &m.Objective, &m.Why); err != nil {
			return nil, err
		}
		m.Lessons = []Lesson{}
		index[m.ID] = len(detail.Modules)
		detail.Modules = append(detail.Modules, m)
	}
	if err := modRows.Err(); err != nil {
		return nil, err
	}

	lessonRows, err := s.pool.Query(ctx,
		`SELECT id, plan_id, module_id, position, title, objective, why, key_concepts,
		        assessment, source_refs, keywords, status, completed_at
		 FROM lessons WHERE plan_id = $1 ORDER BY position`, planID)
	if err != nil {
		return nil, err
	}
	defer lessonRows.Close()
	for lessonRows.Next() {
		var l Lesson
		if err := lessonRows.Scan(&l.ID, &l.PlanID, &l.ModuleID, &l.Position, &l.Title,
			&l.Objective, &l.Why, &l.KeyConcepts, &l.Assessment, &l.SourceRefs,
			&l.Keywords, &l.Status, &l.CompletedAt); err != nil {
			return nil, err
		}
		if i, ok := index[l.ModuleID]; ok {
			detail.Modules[i].Lessons = append(detail.Modules[i].Lessons, l)
		}
	}
	if err := lessonRows.Err(); err != nil {
		return nil, err
	}

	stats, err := s.lessonStatsByPlan(ctx, planID)
	if err != nil {
		return nil, err
	}
	for mi := range detail.Modules {
		for li := range detail.Modules[mi].Lessons {
			l := &detail.Modules[mi].Lessons[li]
			if st, ok := stats[l.ID]; ok {
				l.ReviewDue = st.due
				l.ReviewReps = st.reps
				l.QuizAttempts = st.attempts
				l.QuizAccuracy = st.accuracy
			}
			l.Mastery = masteryOf(l.Status, l.ReviewDue, l.ReviewReps, l.QuizAttempts, l.QuizAccuracy)
		}
	}
	return detail, nil
}

func joinKeywords(words []string) string {
	seen := map[string]bool{}
	out := make([]string, 0, len(words))
	for _, w := range words {
		w = strings.TrimSpace(w)
		if w == "" || seen[strings.ToLower(w)] {
			continue
		}
		seen[strings.ToLower(w)] = true
		out = append(out, truncateRunes(w, 30))
		if len(out) >= 6 {
			break
		}
	}
	return strings.Join(out, ",")
}

type lessonStat struct {
	due      int
	reps     int
	attempts int
	accuracy float64
}

func (s *Store) lessonStatsByPlan(ctx context.Context, planID int64) (map[int64]lessonStat, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT l.id,
		       COALESCE(rv.due, 0), COALESCE(rv.reps, 0),
		       COALESCE(qz.attempts, 0), COALESCE(qz.accuracy, 0)
		FROM lessons l
		LEFT JOIN (
		  SELECT lesson_id,
		         count(*) FILTER (WHERE due_at <= now()) AS due,
		         COALESCE(max(reps), 0) AS reps
		  FROM reviews GROUP BY lesson_id
		) rv ON rv.lesson_id = l.id
		LEFT JOIN (
		  SELECT lesson_id, count(*) AS attempts,
		         COALESCE(avg(score::float / NULLIF(total, 0)), 0) AS accuracy
		  FROM quiz_attempts GROUP BY lesson_id
		) qz ON qz.lesson_id = l.id
		WHERE l.plan_id = $1`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]lessonStat{}
	for rows.Next() {
		var id int64
		var st lessonStat
		if err := rows.Scan(&id, &st.due, &st.reps, &st.attempts, &st.accuracy); err != nil {
			return nil, err
		}
		out[id] = st
	}
	return out, rows.Err()
}

// masteryOf 把课时进度、复习与练习数据归纳成知识掌握状态。
func masteryOf(status string, due, reps, attempts int, accuracy float64) string {
	if status == "done" {
		if due > 0 {
			return "review"
		}
		if attempts > 0 && accuracy >= 0.8 && reps >= 2 {
			return "mastered"
		}
		return "consolidated"
	}
	if status == "doing" || attempts > 0 {
		return "learning"
	}
	return "not_started"
}

// SaveOutline 用新大纲替换计划下已有的模块与课时（同一事务内完成）。
func (s *Store) SaveOutline(ctx context.Context, planID int64, outline Outline) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	if _, err := tx.Exec(ctx, `DELETE FROM modules WHERE plan_id = $1`, planID); err != nil {
		return err
	}
	lessonPos := 0
	for mi, m := range outline.Modules {
		var moduleID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO modules (plan_id, position, title, summary, objective, why)
			 VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
			planID, mi+1, m.Title, m.Summary, m.Objective, m.Why,
		).Scan(&moduleID); err != nil {
			return err
		}
		for _, l := range m.Lessons {
			lessonPos++
			if _, err := tx.Exec(ctx,
				`INSERT INTO lessons (plan_id, module_id, position, title, objective, why,
				                     key_concepts, assessment, source_refs, keywords)
				 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
				planID, moduleID, lessonPos, l.Title, l.Objective, l.Why,
				joinKeywords(l.KeyConcepts), l.Assessment, joinKeywords(l.SourceRefs), joinKeywords(l.Keywords),
			); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE plans SET summary = $2, design_notes = $3, design_run_id = 0,
		 status = 'active', updated_at = now() WHERE id = $1`,
		planID, outline.Summary, outline.DesignNotes,
	); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) GetLesson(ctx context.Context, userID, lessonID int64) (*Lesson, *Plan, error) {
	var l Lesson
	err := s.pool.QueryRow(ctx,
		`SELECT l.id, l.plan_id, l.module_id, l.position, l.title, l.objective, l.why,
		        l.key_concepts, l.assessment, l.source_refs, l.content_md, l.status,
		        COALESCE(m.title,''), l.keywords, l.completed_at,
		        COALESCE(rv.due, 0), COALESCE(rv.reps, 0),
		        COALESCE(qz.attempts, 0), COALESCE(qz.accuracy, 0)
		 FROM lessons l
		 JOIN plans p ON p.id = l.plan_id
		 LEFT JOIN modules m ON m.id = l.module_id
		 LEFT JOIN (
		   SELECT lesson_id,
		          count(*) FILTER (WHERE due_at <= now()) AS due,
		          COALESCE(max(reps), 0) AS reps
		   FROM reviews GROUP BY lesson_id
		 ) rv ON rv.lesson_id = l.id
		 LEFT JOIN (
		   SELECT lesson_id, count(*) AS attempts,
		          COALESCE(avg(score::float / NULLIF(total, 0)), 0) AS accuracy
		   FROM quiz_attempts GROUP BY lesson_id
		 ) qz ON qz.lesson_id = l.id
		 WHERE l.id = $1 AND p.user_id = $2`, lessonID, userID,
	).Scan(&l.ID, &l.PlanID, &l.ModuleID, &l.Position, &l.Title, &l.Objective,
		&l.Why, &l.KeyConcepts, &l.Assessment, &l.SourceRefs,
		&l.Content, &l.Status, &l.ModuleTitle, &l.Keywords, &l.CompletedAt,
		&l.ReviewDue, &l.ReviewReps, &l.QuizAttempts, &l.QuizAccuracy)
	if err != nil {
		return nil, nil, err
	}
	l.Mastery = masteryOf(l.Status, l.ReviewDue, l.ReviewReps, l.QuizAttempts, l.QuizAccuracy)
	plan, err := s.GetPlan(ctx, userID, l.PlanID)
	if err != nil {
		return nil, nil, err
	}
	return &l, plan, nil
}

func (s *Store) SetLessonContent(ctx context.Context, lessonID int64, content string) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE lessons SET content_md = $2 WHERE id = $1`, lessonID, content)
	return err
}

func (s *Store) SetLessonStatus(ctx context.Context, lessonID int64, status string, completed bool) error {
	if completed {
		_, err := s.pool.Exec(ctx,
			`UPDATE lessons SET status = $2, completed_at = COALESCE(completed_at, now()) WHERE id = $1`,
			lessonID, status)
		return err
	}
	_, err := s.pool.Exec(ctx, `UPDATE lessons SET status = $2 WHERE id = $1`, lessonID, status)
	return err
}

func (s *Store) LessonExists(ctx context.Context, userID, lessonID int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT exists(SELECT 1 FROM lessons l JOIN plans p ON p.id = l.plan_id
		               WHERE l.id = $1 AND p.user_id = $2)`, lessonID, userID).Scan(&ok)
	return ok, err
}

func (s *Store) NextLesson(ctx context.Context, userID, planID int64) (*Lesson, error) {
	var l Lesson
	err := s.pool.QueryRow(ctx,
		`SELECT l.id, l.plan_id, l.module_id, l.position, l.title, l.objective, l.status, l.completed_at
		 FROM lessons l JOIN plans p ON p.id = l.plan_id
		 WHERE l.plan_id = $1 AND p.user_id = $2 AND l.status <> 'done'
		 ORDER BY l.position LIMIT 1`, planID, userID,
	).Scan(&l.ID, &l.PlanID, &l.ModuleID, &l.Position, &l.Title, &l.Objective, &l.Status, &l.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &l, nil
}
