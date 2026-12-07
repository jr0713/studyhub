package main

import (
	"net/http"
	"regexp"
	"strings"

	"golang.org/x/crypto/bcrypt"
)

var emailRe = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)

type registerReq struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DemoMode {
		fail(w, http.StatusForbidden, "demo_readonly", "演示环境暂不开放注册，请使用活动提供的测试账号登录")
		return
	}
	var req registerReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	name := strings.TrimSpace(req.Name)
	if !emailRe.MatchString(email) || len(email) > 200 {
		fail(w, http.StatusBadRequest, "bad_email", "请输入有效的邮箱地址")
		return
	}
	if name == "" || len([]rune(name)) > 40 {
		fail(w, http.StatusBadRequest, "bad_name", "昵称长度需在 1-40 个字符之间")
		return
	}
	if len(req.Password) < 8 {
		fail(w, http.StatusBadRequest, "weak_password", "密码至少需要 8 位")
		return
	}
	if len(req.Password) > 72 {
		fail(w, http.StatusBadRequest, "weak_password", "密码不能超过 72 位")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "创建账号失败")
		return
	}
	u, err := s.store.CreateUser(r.Context(), email, name, string(hash))
	if err != nil {
		if isUniqueViolation(err) {
			fail(w, http.StatusConflict, "email_taken", "该邮箱已注册，请直接登录")
			return
		}
		fail(w, http.StatusInternalServerError, "server_error", "创建账号失败")
		return
	}
	if err := s.startSession(r.Context(), w, u.ID); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "创建登录状态失败")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": u})
}

type loginReq struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	u, hash, err := s.store.UserByEmail(r.Context(), email)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) != nil {
		fail(w, http.StatusUnauthorized, "bad_credentials", "邮箱或密码不正确")
		return
	}
	if err := s.startSession(r.Context(), w, u.ID); err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "创建登录状态失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		_ = s.store.DeleteSession(r.Context(), c.Value)
	}
	s.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": currentUser(r)})
}

type updateMeReq struct {
	Name            *string `json:"name"`
	CurrentPassword string  `json:"current_password"`
	NewPassword     string  `json:"new_password"`
}

func (s *Server) handleUpdateMe(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DemoMode {
		fail(w, http.StatusForbidden, "demo_readonly", "演示环境账号资料只读")
		return
	}
	u := currentUser(r)
	var req updateMeReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if name == "" || len([]rune(name)) > 40 {
			fail(w, http.StatusBadRequest, "bad_name", "昵称长度需在 1-40 个字符之间")
			return
		}
		if err := s.store.UpdateUserName(r.Context(), u.ID, name); err != nil {
			fail(w, http.StatusInternalServerError, "server_error", "更新昵称失败")
			return
		}
	}
	if req.NewPassword != "" {
		if len(req.NewPassword) < 8 || len(req.NewPassword) > 72 {
			fail(w, http.StatusBadRequest, "weak_password", "新密码长度需在 8-72 位之间")
			return
		}
		_, hash, err := s.store.UserByEmail(r.Context(), u.Email)
		if err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.CurrentPassword)) != nil {
			fail(w, http.StatusForbidden, "bad_credentials", "当前密码不正确")
			return
		}
		newHash, err := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
		if err != nil {
			fail(w, http.StatusInternalServerError, "server_error", "更新密码失败")
			return
		}
		if err := s.store.UpdateUserPassword(r.Context(), u.ID, string(newHash)); err != nil {
			fail(w, http.StatusInternalServerError, "server_error", "更新密码失败")
			return
		}
	}
	updated, err := s.store.UserByID(r.Context(), u.ID)
	if err != nil {
		fail(w, http.StatusInternalServerError, "server_error", "读取账号信息失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": updated})
}
