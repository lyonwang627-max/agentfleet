// fleetd — agentfleet 控制面进程。
//
// 用法：
//
//	fleetd                              # Postgres 模式（DSN 用环境变量 FLEET_DB 或 --db）
//	fleetd --mem                        # 进程内存储演示模式（零依赖，含 mock runner）
//	fleetd --seed                       # 启动时写入演示工作区（幂等）
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/lyonwang/agentfleet/internal/api"
	"github.com/lyonwang/agentfleet/internal/eval"
	"github.com/lyonwang/agentfleet/internal/gateway"
	"github.com/lyonwang/agentfleet/internal/mcp"
	"github.com/lyonwang/agentfleet/internal/runner"
	"github.com/lyonwang/agentfleet/internal/scheduler"
	"github.com/lyonwang/agentfleet/internal/seed"
	"github.com/lyonwang/agentfleet/internal/store"
	"github.com/lyonwang/agentfleet/internal/webhook"
)

func main() {
	// I41：JSON 结构化日志（采集/Loki 友好；task_id 等为独立字段）
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	var (
		addr      = flag.String("addr", envOr("FLEET_ADDR", ":8090"), "监听地址")
		dbDSN     = flag.String("db", envOr("FLEET_DB", "postgres://fleet:fleet@localhost:5433/fleet?sslmode=disable"), "Postgres DSN")
		useMem    = flag.Bool("mem", envOr("FLEET_MEM", "") == "1", "进程内存储（演示模式，零外部依赖）")
		doSeed    = flag.Bool("seed", envOr("FLEET_SEED", "") == "1", "写入演示工作区（幂等）")
		chatMdl   = flag.String("model", envOr("FLEET_MODEL", "qwen3.5"), "LLM 模型名")
		mcpSpec   = flag.String("mcp", envOr("FLEET_MCP", ""), "MCP server 注册，如 --mcp demo=auto（auto=复用自身作 demo server）")
		claudeBin = flag.String("claude-bin", envOr("FLEET_CLAUDE_BIN", ""), "Claude Code 二进制路径（设置后注册 claude-code runner；空=不注册）")
		mcpWorker = flag.Bool("mcp-demo-worker", false, "内部：作为 MCP demo server 运行（re-exec 由 fleetd 自动使用）")
	)
	flag.Parse()

	// 0) MCP demo worker 模式：本进程作为 stdio MCP server 运行（echo/now 工具）
	if *mcpWorker {
		mcp.RunDemoServer()
		return
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// 1) 存储：Postgres（生产）或内存（演示/测试）
	var st store.Store
	if *useMem {
		st = store.NewMemStore()
		slog.Info("存储模式: mem（--mem 演示）")
	} else {
		pg, err := store.NewPostgresStore(ctx, *dbDSN, envOr("FLEET_CLAIM_STRATEGY", "priority"))
		if err != nil {
			slog.Error("Postgres 连接失败（本地快速体验请用 --mem）", "err", err)
			os.Exit(1)
		}
		st = pg
		slog.Info("存储模式: postgres")
	}

	// 2) LLM 网关 + runner 注册 + MCP server 注册
	llm := gateway.New(*chatMdl)
	runner.Register("mock", runner.NewMock())
	runner.Register("llm", runner.NewLLM(llm))
	// I7：出站 webhook dispatcher（无订阅时空转零成本）
	go webhook.NewDispatcher(st).Run(ctx)
	// K 系列：知识库检索注入 runner（builtin:kb_search——runner 不依赖 store 包，经回调）
	runner.SetKBSearch(func(ctx context.Context, kbID int, query string, topK int) ([]runner.KBHit, error) {
		hits, err := st.SearchKB(ctx, int64(kbID), query, topK)
		if err != nil {
			return nil, err
		}
		out := make([]runner.KBHit, 0, len(hits))
		for _, h := range hits {
			out = append(out, runner.KBHit{DocName: h.DocName, Seq: h.Seq, Content: h.Content})
		}
		return out, nil
	})
	if ccBin := *claudeBin; ccBin != "" {
		runner.Register("claude-code", &runner.ClaudeCodeRunner{Bin: ccBin})
		slog.Info("claude-code runner 已注册", "bin", ccBin)
	}
	if runner.EinoRunnerFactory != nil { // -tags eino 构建时注册（F7）
		runner.Register("eino", runner.EinoRunnerFactory(llm))
		slog.Info("eino runner 可用（-tags eino 构建）")
	}
	for _, spec := range strings.Split(*mcpSpec, ",") {
		if strings.TrimSpace(spec) == "" {
			continue
		}
		name, cmd, _ := strings.Cut(strings.TrimSpace(spec), "=")
		var args []string
		if cmd == "auto" { // 复用自身二进制作为内置 demo server（echo/now）
			exe, err := os.Executable()
			if err != nil {
				slog.Error("mcp auto 启动失败", "err", err)
				os.Exit(1)
			}
			cmd, args = exe, []string{"--mcp-demo-worker"}
		}
		c, err := mcp.Start(ctx, cmd, args, nil)
		if err != nil {
			slog.Error("MCP server 启动失败", "name", name, "err", err)
			os.Exit(1)
		}
		runner.SetMCPServer(name, c)
		tools, _ := c.ListTools(ctx)
		names := make([]string, 0, len(tools))
		for _, t := range tools {
			names = append(names, t.Name)
		}
		slog.Info("MCP server 就绪", "name", name, "tools", names)
	}

	// 3) 事件中枢 + 调度器 + 评测引擎
	hub := scheduler.NewHub(st)
	sched := scheduler.New(st, hub)
	// ADR-0002 步骤级分流：看门狗属判断类调用 → S 档小模型（延迟/成本优先）
	judgeLLM := llm.WithModel(llm.SelectFor(gateway.PurposeJudge))
	sched.SetJudge(judgeLLM)
	slog.Info("模型分流（ADR-0002）", "judge", llm.SelectFor(gateway.PurposeJudge),
		"execute", llm.SelectFor(gateway.PurposeExecute), "review", llm.SelectFor(gateway.PurposeReview))
	eng := &eval.Engine{Store: st, LLM: llm}
	sched.Start(ctx)

	// 4) 种子
	if *doSeed {
		seedRunner := "llm"
		if llm.Mode != "ollama" || *useMem {
			seedRunner = "mock"
		}
		if err := seed.Run(ctx, st, seedRunner, *chatMdl); err != nil {
			slog.Error("seed 失败", "err", err)
			os.Exit(1)
		}
	}

	srv := &api.Server{Store: st, Hub: hub, LLM: llm, Eval: eng, Sched: sched, StartedAt: time.Now()}
	if n, _ := strconv.Atoi(envOr("FLEET_RATE_LIMIT", "")); n > 0 {
		srv.SetRateLimit(n)
		slog.Info("IP 限流开启", "per_minute", n)
	}
	httpSrv := &http.Server{Addr: *addr, Handler: srv.Routes()}

	// 优雅停机：SIGINT/SIGTERM → HTTP Shutdown（排空请求）→ scheduler drain（在途任务跑完）→ MCP 清理
	httpErr := make(chan error, 1)
	go func() { httpErr <- httpSrv.ListenAndServe() }()
	slog.Info("listening", "addr", *addr)

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-httpErr:
		sched.Stop()
		runner.ShutdownMCP()
		st.Close()
		slog.Error("启动失败", "err", err)
		os.Exit(1)
	case <-sigCtx.Done():
		slog.Info("退出信号：HTTP 排空 → 调度器 drain → 退出")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		_ = httpSrv.Shutdown(shutdownCtx)
		cancel()
		sched.Stop()
		runner.ShutdownMCP()
		st.Close()
		slog.Info("优雅退出完成")
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
