package resolve

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/zfslalala/cmt/internal/llm"
)

//go:embed ui/index.html
var uiFS embed.FS

// Server 是冲突解决界面：本地回环 HTTP 服务 + 内嵌页面。
type Server struct {
	session *Session
	client  *llm.Client
	aiCfg   AIConfig
	token   string

	ln  net.Listener
	srv *http.Server

	mu        sync.Mutex
	finished  bool
	finishCh  chan struct{}
	resolving bool
}

// NewServer 创建界面服务；client 为 nil 时表示未配置模型（只能人工选边）。
func NewServer(s *Session, client *llm.Client, cfg AIConfig) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("监听本地端口失败: %w", err)
	}
	srv := &Server{session: s, client: client, aiCfg: cfg, ln: ln, token: randomToken(), finishCh: make(chan struct{})}
	mux := http.NewServeMux()
	mux.HandleFunc("/", srv.handleIndex)
	mux.HandleFunc("/api/state", srv.guard(srv.handleState))
	mux.HandleFunc("/api/resolve", srv.guard(srv.handleResolve))
	mux.HandleFunc("/api/decision", srv.guard(srv.handleDecision))
	mux.HandleFunc("/api/finish", srv.guard(srv.handleFinish))
	srv.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	return srv, nil
}

// URL 返回可直接在浏览器打开的地址（带一次性 token）。
func (s *Server) URL() string {
	return "http://" + s.ln.Addr().String() + "/?t=" + s.token
}

// Start 开始服务；调用方随后应打开浏览器并等待 Done。
func (s *Server) Start() {
	go func() { _ = s.srv.Serve(s.ln) }()
}

// Close 关闭服务。
func (s *Server) Close() error { return s.srv.Close() }

func randomToken() string {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

func (s *Server) guard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-QG-Token") != s.token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := uiFS.ReadFile("ui/index.html")
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.session.Snapshot())
}

type resolveResp struct {
	OK        bool   `json:"ok"`
	Reason    string `json:"reason,omitempty"`
	Message   string `json:"message,omitempty"`
	Applied   int    `json:"applied"`
	Files     int    `json:"files"`
	Conflicts int    `json:"conflicts"`
	ElapsedMs int64  `json:"elapsedMs"`
	Model     string `json:"model"`
}

func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	if s.client == nil {
		writeJSON(w, http.StatusServiceUnavailable, resolveResp{
			OK: false, Reason: "no_key",
			Message: "未配置模型密钥：请设置 CMT_API_KEY，或在 qg.hjson 的 cmt.apiKey 里填写",
		})
		return
	}
	if !s.beginResolve() {
		writeJSON(w, http.StatusTooManyRequests, resolveResp{OK: false, Reason: "busy", Message: "AI 合并正在进行中，请稍候"})
		return
	}
	defer s.endResolve()

	started := time.Now()
	results, err := ResolveAll(r.Context(), s.client, s.session.Files, s.aiCfg)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, resolveResp{
			OK: false, Reason: "upstream", Message: err.Error(),
		})
		return
	}
	applied := s.session.ApplyAI(results)
	writeJSON(w, http.StatusOK, resolveResp{
		OK:        true,
		Applied:   applied,
		Files:     s.session.TextFileCount(),
		Conflicts: s.session.ConflictCount(),
		ElapsedMs: time.Since(started).Milliseconds(),
		Model:     s.aiCfg.Model,
	})
}

type decisionReq struct {
	Path        string                `json:"path"`
	Status      string                `json:"status"`
	Resolutions map[string]Resolution `json:"resolutions"`
}

type decisionResp struct {
	OK      bool        `json:"ok"`
	Message string      `json:"message,omitempty"`
	Done    bool        `json:"done"`
	All     []lossyFile `json:"files"`
}

type lossyFile struct {
	Path   string `json:"path"`
	Status string `json:"status"`
}

func (s *Server) handleDecision(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req decisionReq
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, decisionResp{OK: false, Message: "解析请求失败: " + err.Error()})
		return
	}
	if err := s.session.Decide(req.Path, req.Status, req.Resolutions); err != nil {
		writeJSON(w, http.StatusBadRequest, decisionResp{OK: false, Message: err.Error()})
		return
	}
	resp := decisionResp{OK: true, Done: s.session.AllDecided()}
	for _, f := range s.session.Snapshot().Files {
		resp.All = append(resp.All, lossyFile{Path: f.Path, Status: f.Status})
	}
	if resp.Done {
		s.markFinished()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleFinish(w http.ResponseWriter, r *http.Request) {
	s.markFinished()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// beginResolve 抢一个"正在合并"的标记，避免页面重复点击并发打模型。
func (s *Server) beginResolve() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.resolving {
		return false
	}
	s.resolving = true
	return true
}

func (s *Server) endResolve() {
	s.mu.Lock()
	s.resolving = false
	s.mu.Unlock()
}

func (s *Server) markFinished() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.finished {
		return
	}
	s.finished = true
	close(s.finishCh)
}

// Wait 等待所有文件决策完成、或页面主动结束、或 ctx 取消。
func (s *Server) Wait(ctx context.Context) error {
	select {
	case <-s.session.Done():
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-s.finishCh:
		return nil
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
