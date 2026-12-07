package main

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type GeneratedQuestion struct {
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Answer      int      `json:"answer"`
	Explanation string   `json:"explanation"`
}

func (s *Store) ListQuestions(ctx context.Context, lessonID int64) ([]Question, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, position, question, options, answer, explanation
		 FROM quiz_questions WHERE lesson_id = $1 ORDER BY position`, lessonID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Question{}
	for rows.Next() {
		var q Question
		var raw []byte
		if err := rows.Scan(&q.ID, &q.Position, &q.Question, &raw, &q.Answer, &q.Explanation); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &q.Options); err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

func (s *Store) ReplaceQuestions(ctx context.Context, lessonID int64, qs []GeneratedQuestion) ([]Question, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM quiz_questions WHERE lesson_id = $1`, lessonID); err != nil {
		return nil, err
	}
	for i, q := range qs {
		raw, _ := json.Marshal(q.Options)
		if _, err := tx.Exec(ctx,
			`INSERT INTO quiz_questions (lesson_id, position, question, options, answer, explanation)
			 VALUES ($1, $2, $3, $4, $5, $6)`,
			lessonID, i+1, q.Question, raw, q.Answer, q.Explanation,
		); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return s.ListQuestions(ctx, lessonID)
}

type AnswerInput struct {
	QuestionID int64 `json:"question_id"`
	Choice     int   `json:"choice"`
}

type GradedAnswer struct {
	QuestionID  int64  `json:"question_id"`
	Choice      int    `json:"choice"`
	Correct     bool   `json:"correct"`
	Answer      int    `json:"answer"`
	Explanation string `json:"explanation"`
}

func (s *Store) CreateAttempt(ctx context.Context, userID, lessonID int64, score, total int, answers []GradedAnswer) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var attemptID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO quiz_attempts (user_id, lesson_id, score, total) VALUES ($1,$2,$3,$4) RETURNING id`,
		userID, lessonID, score, total,
	).Scan(&attemptID); err != nil {
		return err
	}
	for _, a := range answers {
		if _, err := tx.Exec(ctx,
			`INSERT INTO quiz_answers (attempt_id, question_id, choice, correct) VALUES ($1,$2,$3,$4)`,
			attemptID, a.QuestionID, a.Choice, a.Correct,
		); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ---------- 复习（简化 SM-2） ----------

func (s *Store) AddReview(ctx context.Context, userID, planID, lessonID int64, concept, detail string) error {
	concept = strings.TrimSpace(concept)
	if concept == "" {
		return nil
	}
	if len([]rune(concept)) > 160 {
		concept = string([]rune(concept)[:160])
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO reviews (user_id, plan_id, lesson_id, concept, detail, due_at)
		 VALUES ($1,$2,$3,$4,$5, now())
		 ON CONFLICT (lesson_id, concept) DO NOTHING`,
		userID, planID, lessonID, concept, detail)
	return err
}

const reviewSelect = `
SELECT r.id, r.plan_id, r.lesson_id, r.concept, r.detail, r.ease, r.interval_days,
       r.reps, r.lapses, r.due_at, r.last_result, p.topic, l.title
FROM reviews r
JOIN plans p ON p.id = r.plan_id
JOIN lessons l ON l.id = r.lesson_id`

func scanReviews(rows pgx.Rows) ([]Review, error) {
	out := []Review{}
	for rows.Next() {
		var r Review
		if err := rows.Scan(&r.ID, &r.PlanID, &r.LessonID, &r.Concept, &r.Detail, &r.Ease,
			&r.IntervalDays, &r.Reps, &r.Lapses, &r.DueAt, &r.LastResult, &r.PlanTopic, &r.LessonTitle); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) DueReviews(ctx context.Context, userID int64, limit int) ([]Review, error) {
	rows, err := s.pool.Query(ctx, reviewSelect+`
		WHERE r.user_id = $1 AND r.due_at <= now()
		ORDER BY r.due_at LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReviews(rows)
}

func (s *Store) AllReviews(ctx context.Context, userID int64, limit int) ([]Review, error) {
	rows, err := s.pool.Query(ctx, reviewSelect+`
		WHERE r.user_id = $1 ORDER BY r.due_at LIMIT $2`, userID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanReviews(rows)
}

func (s *Store) CountDue(ctx context.Context, userID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM reviews WHERE user_id = $1 AND due_at <= now()`, userID).Scan(&n)
	return n, err
}

func (s *Store) GetReview(ctx context.Context, userID, reviewID int64) (*Review, error) {
	rows, err := s.pool.Query(ctx, reviewSelect+` WHERE r.id = $1 AND r.user_id = $2`, reviewID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list, err := scanReviews(rows)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, pgx.ErrNoRows
	}
	return &list[0], nil
}

// GradeReview 依据结果更新复习间隔。result: again/hard/good
func (s *Store) GradeReview(ctx context.Context, userID, reviewID int64, result string) (*Review, error) {
	r, err := s.GetReview(ctx, userID, reviewID)
	if err != nil {
		return nil, err
	}
	ease := r.Ease
	interval := r.IntervalDays
	reps := r.Reps
	lapses := r.Lapses
	var due time.Time

	switch result {
	case "again":
		ease = math.Max(1.3, ease-0.2)
		interval = 1
		reps = 0
		lapses++
		due = time.Now().Add(10 * time.Minute)
	case "hard":
		ease = math.Max(1.3, ease-0.15)
		interval = int(math.Max(1, math.Round(float64(interval)*1.2)))
		reps++
		due = time.Now().Add(time.Duration(interval) * 24 * time.Hour)
	case "good":
		reps++
		switch {
		case reps == 1:
			interval = 1
		case reps == 2:
			interval = 3
		default:
			interval = int(math.Round(float64(interval) * ease))
		}
		ease = math.Min(2.8, ease+0.05)
		due = time.Now().Add(time.Duration(interval) * 24 * time.Hour)
	default:
		return nil, errors.New("无效的复习结果")
	}

	_, err = s.pool.Exec(ctx,
		`UPDATE reviews SET ease=$3, interval_days=$4, reps=$5, lapses=$6, due_at=$7,
		 last_result=$8, updated_at=now() WHERE id=$1 AND user_id=$2`,
		reviewID, userID, ease, interval, reps, lapses, due, result)
	if err != nil {
		return nil, err
	}
	return s.GetReview(ctx, userID, reviewID)
}

// ---------- 辅导对话 ----------

func (s *Store) AddTutorMessage(ctx context.Context, userID, planID, lessonID int64, role, content string) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx,
		`INSERT INTO tutor_messages (user_id, plan_id, lesson_id, role, content)
		 VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		userID, planID, lessonID, role, content).Scan(&id)
	return id, err
}

func (s *Store) ListTutorMessages(ctx context.Context, userID, lessonID int64, limit int) ([]TutorMessage, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, role, content, created_at FROM (
		   SELECT id, role, content, created_at FROM tutor_messages
		   WHERE user_id = $1 AND lesson_id = $2 ORDER BY id DESC LIMIT $3
		 ) t ORDER BY id`, userID, lessonID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TutorMessage{}
	for rows.Next() {
		var m TutorMessage
		if err := rows.Scan(&m.ID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ClearTutorMessages(ctx context.Context, userID, lessonID int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM tutor_messages WHERE user_id=$1 AND lesson_id=$2`, userID, lessonID)
	return err
}

// ---------- 动态 ----------

func (s *Store) AddActivity(ctx context.Context, userID int64, kind, detail string, planID int64) {
	_, _ = s.pool.Exec(ctx,
		`INSERT INTO activity (user_id, kind, detail, plan_id) VALUES ($1,$2,$3,$4)`,
		userID, kind, detail, planID)
}

// ---------- 统计 ----------

func (s *Store) Stats(ctx context.Context, userID int64) (*Stats, error) {
	st := &Stats{Week: []DayStat{}, Recent: []RecentItem{}}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM plans WHERE user_id=$1 AND status<>'archived'`, userID).Scan(&st.Plans); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM lessons l JOIN plans p ON p.id=l.plan_id
		 WHERE p.user_id=$1 AND l.status='done'`, userID).Scan(&st.LessonsDone); err != nil {
		return nil, err
	}
	due, err := s.CountDue(ctx, userID)
	if err != nil {
		return nil, err
	}
	st.DueReviews = due
	if err := s.pool.QueryRow(ctx,
		`SELECT COALESCE(sum(score)::float / NULLIF(sum(total),0), 0)
		 FROM quiz_attempts WHERE user_id=$1`, userID).Scan(&st.QuizAccuracy); err != nil {
		return nil, err
	}

	// 最近 60 天动态，用于计算连续学习与本周柱状图
	rows, err := s.pool.Query(ctx,
		`SELECT created_at FROM activity WHERE user_id=$1 AND created_at > now() - interval '60 days'`,
		userID)
	if err != nil {
		return nil, err
	}
	days := map[string]bool{}
	for rows.Next() {
		var t time.Time
		if err := rows.Scan(&t); err != nil {
			rows.Close()
			return nil, err
		}
		days[t.Local().Format("2006-01-02")] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	streak := 0
	cursor := today
	if !days[cursor.Format("2006-01-02")] {
		cursor = cursor.AddDate(0, 0, -1) // 今天还没学，从昨天开始算
	}
	for days[cursor.Format("2006-01-02")] {
		streak++
		cursor = cursor.AddDate(0, 0, -1)
	}
	st.StreakDays = streak

	counts := map[string]int{}
	weekRows, err := s.pool.Query(ctx,
		`SELECT created_at FROM activity WHERE user_id=$1 AND created_at > now() - interval '8 days'`, userID)
	if err != nil {
		return nil, err
	}
	for weekRows.Next() {
		var t time.Time
		if err := weekRows.Scan(&t); err != nil {
			weekRows.Close()
			return nil, err
		}
		counts[t.Local().Format("2006-01-02")]++
	}
	weekRows.Close()
	labels := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	for i := 6; i >= 0; i-- {
		d := today.AddDate(0, 0, -i)
		key := d.Format("2006-01-02")
		st.Week = append(st.Week, DayStat{Date: key, Label: labels[int(d.Weekday())], Count: counts[key]})
	}

	recentRows, err := s.pool.Query(ctx,
		`SELECT a.kind, a.detail, a.created_at, a.plan_id, COALESCE(p.topic,'')
		 FROM activity a LEFT JOIN plans p ON p.id=a.plan_id
		 WHERE a.user_id=$1 ORDER BY a.id DESC LIMIT 8`, userID)
	if err != nil {
		return nil, err
	}
	defer recentRows.Close()
	for recentRows.Next() {
		var it RecentItem
		if err := recentRows.Scan(&it.Kind, &it.Detail, &it.At, &it.PlanID, &it.PlanName); err != nil {
			return nil, err
		}
		st.Recent = append(st.Recent, it)
	}
	return st, recentRows.Err()
}

// ---------- 设置 ----------

func (s *Store) GetLLMSettings(ctx context.Context) (LLMSettings, error) {
	var l LLMSettings
	err := s.pool.QueryRow(ctx,
		`SELECT llm_format, base_url, model, api_key FROM app_settings WHERE id=1`,
	).Scan(&l.Format, &l.BaseURL, &l.Model, &l.APIKey)
	return l, err
}

func (s *Store) SaveLLMSettings(ctx context.Context, l LLMSettings) error {
	_, err := s.pool.Exec(ctx,
		`UPDATE app_settings SET llm_format=$1, base_url=$2, model=$3, api_key=$4, updated_at=now() WHERE id=1`,
		l.Format, l.BaseURL, l.Model, l.APIKey)
	return err
}
