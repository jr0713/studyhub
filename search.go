package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

type SearchResult struct {
	Title    string `json:"title"`
	URL      string `json:"url"`
	Snippet  string `json:"snippet"`
	Query    string `json:"query"`
	Provider string `json:"provider"`
}

func searchHTTPClient(proxy string) *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if strings.TrimSpace(proxy) != "" {
		if u, err := url.Parse(strings.TrimSpace(proxy)); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &http.Client{Timeout: 20 * time.Second, Transport: transport}
}

func webSearch(ctx context.Context, cfg SearchSettings, query string, limit int) ([]SearchResult, error) {
	provider := strings.ToLower(strings.TrimSpace(cfg.Provider))
	if provider == "" || provider == "off" {
		return nil, errors.New("网络检索未启用")
	}
	if limit <= 0 || limit > 10 {
		limit = 6
	}
	client := searchHTTPClient(cfg.Proxy)
	var results []SearchResult
	var err error
	switch provider {
	case "bing":
		results, err = searchBing(ctx, client, query, limit)
	case "tavily":
		results, err = searchTavily(ctx, client, cfg, query, limit)
	case "serper":
		results, err = searchSerper(ctx, client, cfg, query, limit)
	case "brave":
		results, err = searchBrave(ctx, client, cfg, query, limit)
	case "searxng":
		results, err = searchSearx(ctx, client, cfg, query, limit)
	default:
		return nil, fmt.Errorf("不支持的检索服务: %s", provider)
	}
	if err != nil {
		return nil, err
	}
	out := make([]SearchResult, 0, len(results))
	seen := map[string]bool{}
	for _, r := range results {
		r.Title = strings.TrimSpace(r.Title)
		r.Snippet = strings.TrimSpace(strings.TrimSuffix(r.Snippet, "阅读更多"))
		r.URL = strings.TrimSpace(r.URL)
		if r.Title == "" || r.URL == "" || !(strings.HasPrefix(r.URL, "http://") || strings.HasPrefix(r.URL, "https://")) {
			continue
		}
		key := normalizeURL(r.URL)
		if seen[key] {
			continue
		}
		seen[key] = true
		r.Query = query
		r.Provider = provider
		out = append(out, r)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func normalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return strings.ToLower(raw)
	}
	u.Fragment = ""
	host := strings.ToLower(u.Host)
	path := strings.TrimSuffix(u.Path, "/")
	return host + path + "?" + u.RawQuery
}

func searchBing(ctx context.Context, client *http.Client, query string, limit int) ([]SearchResult, error) {
	u := "https://www.bing.com/search?q=" + url.QueryEscape(query) + "&setlang=zh-hans&cc=cn&count=" + fmt.Sprint(limit)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,en;q=0.6")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Bing 检索失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Bing 返回 %d", resp.StatusCode)
	}
	return parseBing(resp.Body, query, limit), nil
}

func hasClass(t html.Token, class string) bool {
	for _, a := range t.Attr {
		if a.Key == "class" && strings.Contains(" "+a.Val+" ", " "+class+" ") {
			return true
		}
	}
	return false
}

func parseBing(r io.Reader, query string, limit int) []SearchResult {
	z := html.NewTokenizer(r)
	var out []SearchResult
	inAlgo, inH2, inTitle, inP := false, false, false, false
	var cur SearchResult
	var title, snippet strings.Builder
	flush := func() {
		if cur.URL == "" {
			return
		}
		cur.Title = strings.TrimSpace(title.String())
		cur.Snippet = strings.TrimSpace(snippet.String())
		cur.Query = query
		cur.Provider = "bing"
		if cur.Title != "" && cur.Snippet != "" {
			out = append(out, cur)
		}
		cur = SearchResult{}
		title.Reset()
		snippet.Reset()
	}
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		tok := z.Token()
		switch tt {
		case html.StartTagToken:
			if tok.Data == "li" && hasClass(tok, "b_algo") {
				inAlgo = true
				cur = SearchResult{}
				title.Reset()
				snippet.Reset()
				continue
			}
			if !inAlgo {
				continue
			}
			switch tok.Data {
			case "h2":
				inH2 = true
			case "a":
				if inH2 {
					for _, a := range tok.Attr {
						if a.Key == "href" {
							cur.URL = a.Val
						}
					}
					inTitle = true
				}
			case "p":
				inP = true
			}
		case html.EndTagToken:
			if !inAlgo {
				continue
			}
			switch tok.Data {
			case "a":
				inTitle = false
			case "h2":
				inH2 = false
			case "p":
				inP = false
			case "li":
				flush()
				inAlgo = false
				inH2, inTitle, inP = false, false, false
			}
		case html.TextToken:
			if !inAlgo {
				continue
			}
			txt := html.UnescapeString(string(tok.Data))
			if inTitle {
				title.WriteString(txt)
			} else if inP {
				snippet.WriteString(txt)
			}
		}
		if len(out) >= limit {
			break
		}
	}
	return out
}

func searchTavily(ctx context.Context, client *http.Client, cfg SearchSettings, query string, limit int) ([]SearchResult, error) {
	payload, _ := json.Marshal(map[string]any{
		"api_key": cfg.APIKey, "query": query, "max_results": limit, "search_depth": "basic",
	})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.tavily.com/search", strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Tavily 检索失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Tavily 返回 %d: %s", resp.StatusCode, truncateRunes(string(raw), 200))
	}
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("Tavily 响应解析失败")
	}
	res := make([]SearchResult, 0, len(out.Results))
	for _, r := range out.Results {
		res = append(res, SearchResult{Title: r.Title, URL: r.URL, Snippet: r.Content})
	}
	return res, nil
}

func searchSerper(ctx context.Context, client *http.Client, cfg SearchSettings, query string, limit int) ([]SearchResult, error) {
	payload, _ := json.Marshal(map[string]any{"q": query, "num": limit, "hl": "zh-cn"})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://google.serper.dev/search", strings.NewReader(string(payload)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-KEY", cfg.APIKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Serper 检索失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Serper 返回 %d: %s", resp.StatusCode, truncateRunes(string(raw), 200))
	}
	var out struct {
		Organic []struct {
			Title   string `json:"title"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
		} `json:"organic"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("Serper 响应解析失败")
	}
	res := make([]SearchResult, 0, len(out.Organic))
	for _, r := range out.Organic {
		res = append(res, SearchResult{Title: r.Title, URL: r.Link, Snippet: r.Snippet})
	}
	return res, nil
}

func searchBrave(ctx context.Context, client *http.Client, cfg SearchSettings, query string, limit int) ([]SearchResult, error) {
	u := "https://api.search.brave.com/res/v1/web/search?count=" + fmt.Sprint(limit) + "&q=" + url.QueryEscape(query)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", cfg.APIKey)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Brave 检索失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("Brave 返回 %d: %s", resp.StatusCode, truncateRunes(string(raw), 200))
	}
	var out struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("Brave 响应解析失败")
	}
	res := make([]SearchResult, 0, len(out.Web.Results))
	for _, r := range out.Web.Results {
		res = append(res, SearchResult{Title: r.Title, URL: r.URL, Snippet: r.Description})
	}
	return res, nil
}

func searchSearx(ctx context.Context, client *http.Client, cfg SearchSettings, query string, limit int) ([]SearchResult, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, errors.New("SearXNG 需要填写实例地址")
	}
	u := base + "/search?format=json&q=" + url.QueryEscape(query)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("SearXNG 检索失败: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("SearXNG 返回 %d", resp.StatusCode)
	}
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Content string `json:"content"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, errors.New("SearXNG 响应解析失败")
	}
	res := make([]SearchResult, 0, len(out.Results))
	for _, r := range out.Results {
		res = append(res, SearchResult{Title: r.Title, URL: r.URL, Snippet: r.Content})
	}
	return res, nil
}

func scoreWebResult(r SearchResult, topic string) int {
	topic = strings.ToLower(strings.TrimSpace(topic))
	title := strings.ToLower(r.Title)
	snippet := strings.ToLower(r.Snippet)
	u := strings.ToLower(r.URL)
	score := 0
	if topic != "" && strings.Contains(title, topic) {
		score += 5
	}
	for _, term := range queryTerms(topic) {
		if strings.Contains(title, term) {
			score += 2
		}
		if strings.Contains(snippet, term) {
			score++
		}
	}
	if strings.HasPrefix(u, "https://") {
		score++
	}
	if host := strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")); topic != "" {
		compact := strings.ReplaceAll(topic, " ", "")
		if len([]rune(compact)) >= 3 && strings.Contains(host, compact) {
			score += 4
		}
	}
	if strings.Contains(title, "官方") || strings.Contains(title, "official") {
		score += 2
	}
	for _, good := range []string{"github.com", "docs.", "developer.", "wikipedia.org", ".edu", ".gov"} {
		if strings.Contains(u, good) {
			score += 2
			break
		}
	}
	if strings.Contains(u, "bing.com") || strings.Contains(u, "microsofttranslator") {
		score -= 4
	}
	return score
}

// researchPlan 在生成大纲前联网检索，并把真实链接落库供资源页展示。
func (s *Server) researchPlan(ctx context.Context, plan *Plan, source string) ([]SearchResult, error) {
	cfg, err := s.store.GetSearchSettings(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Configured() {
		return nil, nil
	}
	queries := []string{
		plan.Topic + " 官方文档 教程",
		plan.Topic + " 架构 原理 设计",
		plan.Topic + " 入门 实战",
	}
	if strings.TrimSpace(plan.Goal) != "" {
		queries = append(queries, plan.Topic+" "+truncateRunes(strings.TrimSpace(plan.Goal), 36))
	}
	type outcome struct {
		results []SearchResult
		err     error
	}
	rctx, cancel := context.WithTimeout(ctx, 28*time.Second)
	defer cancel()
	ch := make(chan outcome, len(queries))
	var wg sync.WaitGroup
	for _, q := range queries {
		wg.Add(1)
		go func(query string) {
			defer wg.Done()
			rs, err := webSearch(rctx, cfg, query, 6)
			ch <- outcome{results: rs, err: err}
		}(q)
	}
	wg.Wait()
	close(ch)
	all := []SearchResult{}
	var lastErr error
	for out := range ch {
		if out.err != nil {
			lastErr = out.err
			continue
		}
		all = append(all, out.results...)
	}
	if len(all) == 0 {
		if lastErr != nil {
			return nil, fmt.Errorf("联网检索失败: %w", lastErr)
		}
		return nil, nil
	}
	seen := map[string]bool{}
	unique := make([]SearchResult, 0, len(all))
	for _, r := range all {
		key := normalizeURL(r.URL)
		if seen[key] {
			continue
		}
		seen[key] = true
		unique = append(unique, r)
	}
	sort.SliceStable(unique, func(i, j int) bool {
		si, sj := scoreWebResult(unique[i], plan.Topic), scoreWebResult(unique[j], plan.Topic)
		if si == sj {
			return unique[i].Title < unique[j].Title
		}
		return si > sj
	})
	if len(unique) > 8 {
		unique = unique[:8]
	}
	if err := s.store.ReplaceWebResources(ctx, plan.ID, unique); err != nil {
		return unique, err
	}
	return unique, nil
}

func researchDigest(results []SearchResult) string {
	if len(results) == 0 {
		return ""
	}
	var sb strings.Builder
	for i, r := range results {
		sb.WriteString(fmt.Sprintf("%d. %s — %s\n   %s\n", i+1, r.Title, r.URL, truncateRunes(r.Snippet, 220)))
	}
	return sb.String()
}
