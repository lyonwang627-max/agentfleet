package scheduler

import (
	"context"
	"strings"
	"testing"

	"github.com/lyonwang/agentfleet/internal/model"
	"github.com/lyonwang/agentfleet/internal/runner"
	"github.com/lyonwang/agentfleet/internal/store"
)

// K2 任务检索增强：绑定 KB 的任务 execute 时检索注入「参考资料」段——确定性注入不跑 LLM。
func TestKBInjection(t *testing.T) {
	st := store.NewMemStore()
	s := New(st, NewHub(st))
	ctx := context.Background()
	aid, _ := st.CreateAgent(ctx, &model.Agent{Name: "kbinj", Model: "mock", Runner: "mock", Enabled: true})
	kid, _ := st.CreateKB(ctx, &model.KnowledgeBase{Name: "运维手册"})
	st.SaveKBDoc(ctx, &model.KBDoc{KBID: kid, Name: "发布流程", Content: "发布前必须检查 staging 数据库只读副本状态，确认无慢查询堆积。"})

	tid, _ := st.CreateTask(ctx, &model.Task{Title: "发布检查", Prompt: "帮我检查 staging 数据库状态并发布", AgentID: aid, KBIDs: []int64{kid}})
	_ = st.UpdateTask(ctx, tid, store.TaskPatch{Status: ptrStatus(model.TaskRunning)})
	task, _ := st.GetTask(ctx, tid)

	capR := &captureRunner{}
	runner.Register("mock", capR)
	t.Cleanup(func() { runner.Register("mock", runner.NewMock()) })
	s.execute(ctx, *task)

	if capR.captured == nil {
		t.Fatal("execute 未运行")
	}
	prompt := capR.captured.Task.Prompt
	if !strings.Contains(prompt, "[参考资料（知识库检索）]") {
		t.Fatal("缺知识库注入段")
	}
	for _, want := range []string{"运维手册", "发布流程", "staging 数据库只读副本"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("注入段缺 %q", want)
		}
	}
	// 任务本体 prompt 不被改写（注入只发生在给 runner 的副本）
	orig, _ := st.GetTask(ctx, tid)
	if strings.Contains(orig.Prompt, "[参考资料") {
		t.Fatal("任务本体 prompt 不应被改写")
	}
}

// 预算与 fail-open：检索段 ≤8 条 + ≤3000 字符；KB 已删跳过不阻塞执行。
func TestKBInjectionBudgetAndFailOpen(t *testing.T) {
	st := store.NewMemStore()
	s := New(st, NewHub(st))
	ctx := context.Background()
	aid, _ := st.CreateAgent(ctx, &model.Agent{Name: "kbbud", Model: "mock", Runner: "mock", Enabled: true})
	kid, _ := st.CreateKB(ctx, &model.KnowledgeBase{Name: "大库"})
	// 12 个命中分段（超出 8 条预算）——每段都含检索词"集群"
	for i := 0; i < 12; i++ {
		st.SaveKBDoc(ctx, &model.KBDoc{KBID: kid, Name: "d" + string(rune('A'+i)), Content: "集群规范第" + string(rune('A'+i)) + "条"})
	}
	tid, _ := st.CreateTask(ctx, &model.Task{Title: "集群巡检", Prompt: "集群", AgentID: aid, KBIDs: []int64{kid, 99999}}) // 99999 不存在
	_ = st.UpdateTask(ctx, tid, store.TaskPatch{Status: ptrStatus(model.TaskRunning)})
	task, _ := st.GetTask(ctx, tid)

	capR := &captureRunner{}
	runner.Register("mock", capR)
	t.Cleanup(func() { runner.Register("mock", runner.NewMock()) })
	s.execute(ctx, *task)

	if capR.captured == nil {
		t.Fatal("execute 未运行")
	}
	prompt := capR.captured.Task.Prompt
	start := strings.Index(prompt, "[参考资料（知识库检索）]")
	if start < 0 {
		t.Fatal("缺知识库注入段")
	}
	end := len(prompt)
	if i := strings.Index(prompt[start:], "\n\n["); i > 0 {
		end = start + i
	}
	seg := prompt[start:end]
	if n := len([]rune(seg)); n > 3100 {
		t.Fatalf("注入段超预算: %d rune", n)
	}
	if strings.Count(seg, "\n- [") > 8 {
		t.Fatalf("超 8 条预算: %d", strings.Count(seg, "\n- ["))
	}
}

// B：agent 默认知识库——任务未绑时兜底注入；任务显式绑定优先于 agent 默认。
func TestAgentDefaultKB(t *testing.T) {
	st := store.NewMemStore()
	s := New(st, NewHub(st))
	ctx := context.Background()
	kid, _ := st.CreateKB(ctx, &model.KnowledgeBase{Name: "巡检手册"})
	st.SaveKBDoc(ctx, &model.KBDoc{KBID: kid, Name: "规程", Content: "巡检必须检查磁盘使用率与慢查询堆积情况。"})
	aid, _ := st.CreateAgent(ctx, &model.Agent{Name: "默认库agent", Model: "mock", Runner: "mock", Enabled: true, KBIDs: []int64{kid}})

	run := func(title, prompt string, kbIDs ...int64) string {
		tid, _ := st.CreateTask(ctx, &model.Task{Title: title, Prompt: prompt, AgentID: aid, KBIDs: kbIDs})
		_ = st.UpdateTask(ctx, tid, store.TaskPatch{Status: ptrStatus(model.TaskRunning)})
		task, _ := st.GetTask(ctx, tid)
		capR := &captureRunner{}
		runner.Register("mock", capR)
		t.Cleanup(func() { runner.Register("mock", runner.NewMock()) })
		s.execute(ctx, *task)
		if capR.captured == nil {
			t.Fatal("execute 未运行")
		}
		return capR.captured.Task.Prompt
	}

	// 任务未绑 → agent 默认库兜底
	prompt := run("磁盘巡检", "检查磁盘")
	if !strings.Contains(prompt, "[参考资料（知识库检索）]") || !strings.Contains(prompt, "磁盘使用率") {
		t.Fatalf("agent 默认库未兜底注入: %q", prompt)
	}

	// 任务显式绑另一个库 → 覆盖默认（不含默认库内容）
	kid2, _ := st.CreateKB(ctx, &model.KnowledgeBase{Name: "其他库"})
	st.SaveKBDoc(ctx, &model.KBDoc{KBID: kid2, Name: "无关文档", Content: "磁盘使用率"})
	prompt2 := run("磁盘巡检2", "检查磁盘", kid2)
	if !strings.Contains(prompt2, "其他库") {
		t.Fatalf("任务显式绑定未覆盖 agent 默认: %q", prompt2)
	}
}

// A：知识引用溯源——绑定 KB 的任务执行后 run.citations 与注入段同源可回读。
func TestKBCitationsOnRun(t *testing.T) {
	st := store.NewMemStore()
	s := New(st, NewHub(st))
	ctx := context.Background()
	kid, _ := st.CreateKB(ctx, &model.KnowledgeBase{Name: "溯源手册"})
	st.SaveKBDoc(ctx, &model.KBDoc{KBID: kid, Name: "发布流程", Content: "发布前检查 staging 只读副本与慢查询。"})
	aid, _ := st.CreateAgent(ctx, &model.Agent{Name: "cit", Model: "mock", Runner: "mock", Enabled: true})

	tid, _ := st.CreateTask(ctx, &model.Task{Title: "发布检查", Prompt: "检查 staging", AgentID: aid, KBIDs: []int64{kid}})
	_ = st.UpdateTask(ctx, tid, store.TaskPatch{Status: ptrStatus(model.TaskRunning)})
	task, _ := st.GetTask(ctx, tid)
	capR := &captureRunner{}
	runner.Register("mock", capR)
	t.Cleanup(func() { runner.Register("mock", runner.NewMock()) })
	s.execute(ctx, *task)

	runs, _ := st.ListRuns(ctx, tid)
	if len(runs) == 0 {
		t.Fatal("无 run")
	}
	run, _ := st.GetRun(ctx, runs[0].ID)
	if len(run.Citations) != 1 {
		t.Fatalf("citations 应 1 条: %+v", run.Citations)
	}
	c := run.Citations[0]
	if c.KBID != kid || c.KBName != "溯源手册" || c.DocName != "发布流程" || c.Seq != 1 || c.Score <= 0 {
		t.Fatalf("citation 字段不符: %+v", c)
	}
}

// F3 交互回归：审批记录写进 task.Prompt 后，检索 query 须剥离审批段——
// 否则「人工放行/演示验收」等流程词在知识文档中不存在，段间 AND 检索全灭。
func TestKBQueryStripsApprovalRecord(t *testing.T) {
	st := store.NewMemStore()
	s := New(st, NewHub(st))
	ctx := context.Background()
	kid, _ := st.CreateKB(ctx, &model.KnowledgeBase{Name: "巡检手册"})
	st.SaveKBDoc(ctx, &model.KBDoc{KBID: kid, Name: "规程", Content: "巡检必须检查磁盘使用率与慢查询堆积情况。"})
	aid, _ := st.CreateAgent(ctx, &model.Agent{Name: "appr", Model: "mock", Runner: "mock", Enabled: true, KBIDs: []int64{kid}})

	tid, _ := st.CreateTask(ctx, &model.Task{Title: "磁盘巡检", Prompt: "检查磁盘\n\n[审批记录] 2026-12-05 10:09 人工放行\n审批意见: 演示验收", AgentID: aid})
	_ = st.UpdateTask(ctx, tid, store.TaskPatch{Status: ptrStatus(model.TaskRunning)})
	task, _ := st.GetTask(ctx, tid)
	capR := &captureRunner{}
	runner.Register("mock", capR)
	t.Cleanup(func() { runner.Register("mock", runner.NewMock()) })
	s.execute(ctx, *task)

	if capR.captured == nil {
		t.Fatal("execute 未运行")
	}
	prompt := capR.captured.Task.Prompt
	if !strings.Contains(prompt, "[参考资料（知识库检索）]") {
		t.Fatal("审批记录污染了检索 query——注入段消失")
	}
	runs, _ := st.ListRuns(ctx, tid)
	if len(runs) == 0 || len(runs[0].Citations) != 1 {
		t.Fatalf("citations 应落: %+v", runs)
	}
}
