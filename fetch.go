package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

func validatePublicURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return errors.New("URL 不是有效的 http/https 地址")
	}
	ips, err := net.DefaultResolver.LookupIP(context.Background(), "ip", u.Hostname())
	if err != nil {
		return errors.New("无法解析目标域名")
	}
	for _, ip := range ips {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
			ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return errors.New("不允许访问内网地址")
		}
	}
	return nil
}

func fetchURLText(ctx context.Context, proxy, rawURL string, maxRunes int) (string, error) {
	if err := validatePublicURL(rawURL); err != nil {
		return "", err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if strings.TrimSpace(proxy) != "" {
		if u, err := url.Parse(strings.TrimSpace(proxy)); err == nil {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	client := &http.Client{
		Timeout:   20 * time.Second,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("重定向次数过多")
			}
			return validatePublicURL(req.URL.String())
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,text/plain;q=0.9,*/*;q=0.5")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", errors.New("页面返回 " + resp.Status)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(ct, "text/html") && !strings.Contains(ct, "text/plain") && ct != "" {
		return "", errors.New("不是可读的网页内容")
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	var text string
	if strings.Contains(ct, "text/plain") {
		text = string(raw)
	} else {
		text = htmlToText(raw)
	}
	text = strings.Join(strings.Fields(text), " ")
	text = truncateRunes(text, maxRunes)
	return text, nil
}

func htmlToText(raw []byte) string {
	z := html.NewTokenizer(strings.NewReader(string(raw)))
	var sb strings.Builder
	skip := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		tok := z.Token()
		switch tt {
		case html.StartTagToken:
			switch tok.Data {
			case "script", "style", "noscript", "svg", "head", "nav", "footer", "iframe":
				skip++
			case "p", "div", "li", "h1", "h2", "h3", "h4", "br", "tr":
				if skip == 0 {
					sb.WriteString("\n")
				}
			}
		case html.EndTagToken:
			switch tok.Data {
			case "script", "style", "noscript", "svg", "head", "nav", "footer", "iframe":
				if skip > 0 {
					skip--
				}
			}
		case html.TextToken:
			if skip == 0 {
				sb.WriteString(html.UnescapeString(string(tok.Data)))
				sb.WriteString(" ")
			}
		}
	}
	return sb.String()
}
