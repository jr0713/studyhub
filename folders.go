package main

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

var skipDirNames = map[string]bool{
	".git": true, ".next": true, "node_modules": true, "vendor": true,
	"dist": true, "build": true, "out": true, "target": true, "bin": true,
	"obj": true, "coverage": true, ".cache": true, "__pycache__": true,
	".venv": true, "venv": true, ".idea": true, ".vscode": true,
	"screenshots": true, "media": true, "database": true,
}

var textExts = map[string]bool{
	".md": true, ".markdown": true, ".txt": true, ".rst": true, ".adoc": true,
	".json": true, ".yaml": true, ".yml": true, ".toml": true, ".ini": true, ".conf": true,
	".xml": true, ".sql": true, ".go": true, ".ts": true, ".tsx": true, ".js": true, ".jsx": true,
	".py": true, ".java": true, ".kt": true, ".rs": true, ".c": true, ".h": true, ".cpp": true,
	".hpp": true, ".cs": true, ".rb": true, ".php": true, ".swift": true, ".sh": true,
	".ps1": true, ".bash": true, ".zsh": true, ".lua": true, ".dart": true, ".scala": true,
	".vue": true, ".svelte": true, ".html": true, ".css": true, ".scss": true, ".less": true,
}

var skipFileNames = map[string]bool{
	"package-lock.json": true, "yarn.lock": true, "pnpm-lock.yaml": true,
	"go.sum": true, "cargo.lock": true, "poetry.lock": true,
	".env": true, ".env.local": true, ".npmrc": true, ".pypirc": true,
	"changelog": true, "changelog.md": true, "changes.md": true, "history.md": true,
	"release-notes.md": true, "releases.md": true, "news.md": true,
	"authors.md": true, "contributors.md": true, "code_of_conduct.md": true,
}

func sensitiveName(name string) bool {
	low := strings.ToLower(name)
	if strings.HasPrefix(low, ".env") || strings.HasPrefix(low, "id_rsa") ||
		strings.HasPrefix(low, "id_ed25519") || strings.Contains(low, "credential") ||
		strings.Contains(low, "secret") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".keystore"} {
		if strings.HasSuffix(low, ext) {
			return true
		}
	}
	return skipFileNames[low]
}

func filePriority(rel, name string) int {
	low := strings.ToLower(name)
	ext := strings.ToLower(filepath.Ext(name))
	if strings.HasPrefix(low, "readme") || strings.HasPrefix(low, "architecture") || strings.HasPrefix(low, "design") {
		return 0
	}
	if ext == ".md" || ext == ".markdown" || ext == ".rst" || ext == ".adoc" || ext == ".txt" {
		return 0
	}
	switch low {
	case "go.mod", "package.json", "requirements.txt", "pyproject.toml", "pom.xml", "cargo.toml", "makefile", "dockerfile":
		return 1
	}
	lowRel := strings.ToLower(rel)
	if strings.Contains(lowRel, "test") || strings.Contains(lowRel, "spec") {
		return 3
	}
	if textExts[ext] {
		return 2
	}
	return 9
}

type folderCandidate struct {
	abs  string
	rel  string
	prio int
	size int64
}

func scanFolder(rawPath string) (*FolderScanResult, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return nil, errors.New("请填写文件夹路径")
	}
	abs, err := filepath.Abs(rawPath)
	if err != nil {
		return nil, errors.New("无法解析文件夹路径")
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return nil, errors.New("文件夹不存在或不是目录")
	}

	const maxFiles = 300
	const maxChars = 150000
	const perFileLimit = 400 * 1024

	var candidates []folderCandidate
	skippedDirs := 0
	skippedFiles := 0
	err = filepath.WalkDir(abs, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != abs && (skipDirNames[strings.ToLower(name)] || strings.HasPrefix(name, ".")) {
				skippedDirs++
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			skippedFiles++
			return nil
		}
		if strings.HasPrefix(name, ".") || sensitiveName(name) {
			skippedFiles++
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !textExts[ext] {
			skippedFiles++
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.Size() > perFileLimit {
			skippedFiles++
			return nil
		}
		rel, err := filepath.Rel(abs, path)
		if err != nil {
			rel = name
		}
		candidates = append(candidates, folderCandidate{
			abs: path, rel: filepath.ToSlash(rel), prio: filePriority(rel, name), size: fi.Size(),
		})
		return nil
	})
	if err != nil {
		return nil, errors.New("读取文件夹失败")
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].prio == candidates[j].prio {
			return candidates[i].rel < candidates[j].rel
		}
		return candidates[i].prio < candidates[j].prio
	})

	var sb strings.Builder
	files := 0
	chars := 0
	truncated := false
	for _, c := range candidates {
		if files >= maxFiles || chars >= maxChars {
			truncated = true
			break
		}
		raw, err := os.ReadFile(c.abs)
		if err != nil || len(raw) == 0 {
			continue
		}
		if bytes.IndexByte(raw[:minInt(len(raw), 8192)], 0) >= 0 {
			skippedFiles++
			continue
		}
		if !utf8.Valid(raw) {
			raw = bytes.ToValidUTF8(raw, []byte("�"))
		}
		text := strings.TrimSpace(string(raw))
		if text == "" {
			continue
		}
		remaining := maxChars - chars
		textRunes := []rune(text)
		if len(textRunes) > remaining {
			textRunes = textRunes[:remaining]
			text = string(textRunes)
			truncated = true
		}
		header := "\n\n===== FILE: " + c.rel + " =====\n"
		sb.WriteString(header)
		sb.WriteString(text)
		files++
		chars += len([]rune(header)) + len([]rune(text))
		if truncated {
			break
		}
	}
	if files == 0 {
		return nil, errors.New("没有找到可读取的文本/代码文件（已跳过依赖目录、二进制与敏感文件）")
	}
	skipped := ""
	if skippedDirs > 0 || skippedFiles > 0 {
		skipped = "已跳过 " + itoa(skippedDirs) + " 个依赖/隐藏目录、" + itoa(skippedFiles) + " 个二进制/超大/敏感文件"
	}
	if truncated {
		if skipped != "" {
			skipped += "；"
		}
		skipped += "内容较多，已截断"
	}
	return &FolderScanResult{
		Path: abs, Text: strings.TrimSpace(sb.String()), Files: files,
		Chars: len([]rune(sb.String())), Truncated: truncated, Skipped: skipped,
	}, nil
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	buf := [20]byte{}
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

type folderScanReq struct {
	Path string `json:"path"`
}

func (s *Server) handleFolderScan(w http.ResponseWriter, r *http.Request) {
	if s.cfg.DemoMode {
		fail(w, http.StatusForbidden, "demo_readonly", "演示环境不读取服务器本地文件夹")
		return
	}
	var req folderScanReq
	if err := decodeJSON(r, &req); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "请求格式不正确")
		return
	}
	result, err := scanFolder(req.Path)
	if err != nil {
		fail(w, http.StatusBadRequest, "folder_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folder": result})
}
