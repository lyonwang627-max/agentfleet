// Package model 定义领域对象。字段与 docs/api-contract.md 一一对应。
package model

import "time"

type Agent struct {
	ID             int64          `json:"id"`
	Name           string         `json:"name"`
	Role           string         `json:"role"`
	SystemPrompt   string         `json:"system_prompt"`
	Model          string         `json:"model"`
	Tools          []string       `json:"tools"`
	KBIDs          []int64        `json:"kb_ids,omitempty"` // B：agent 默认绑定知识库（任务未绑时兜底检索注入）
	Runner         string         `json:"runner"`           // llm | mock
	MaxConcurrency int            `json:"max_concurrency"`
	TokenBudget24h int            `json:"token_budget_24h"`
	DraftConfig    map[string]any `json:"draft_config,omitempty"`    // I14 未发布草稿（nil=与线上一致）
	RampingVersion int            `json:"ramping_version,omitempty"` // I38：灰度目标版本（0=无灰度）
	RampPct        int            `json:"ramp_pct,omitempty"`        // I38：灰度百分比 [0,100] // 24h token 预算；0=不限
	Enabled        bool           `json:"enabled"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// 任务状态机：queued -> running -> (review -> queued | done | failed -> queued)
type TaskStatus string

const (
	TaskQueued   TaskStatus = "queued"
	TaskRunning  TaskStatus = "running"
	TaskReview   TaskStatus = "review"
	TaskDone     TaskStatus = "done"
	TaskFailed   TaskStatus = "failed"
	TaskCanceled TaskStatus = "canceled"
)

type Task struct {
	ID           int64      `json:"id"`
	Title        string     `json:"title"`
	Prompt       string     `json:"prompt"`
	AgentID      int64      `json:"agent_id"`
	AgentName    string     `json:"agent_name,omitempty"`
	Priority     int        `json:"priority"` // 1-9，9 最高
	Status       TaskStatus `json:"status"`
	DependsOn    []int64    `json:"depends_on"`
	WorkspaceID  int64      `json:"workspace_id,omitempty"` // 绑定执行环境（0=不绑定）
	SquadID      int64      `json:"squad_id,omitempty"`     // 分给小队（I30：执行时唤醒 leader）
	ProjectID    int64      `json:"project_id,omitempty"`   // 所属项目（Multica 对标）
	Labels       []string   `json:"labels,omitempty"`       // 标签（Multica 对标）
	SteerNote    string     `json:"-"`                      // 运行中插话（Steer，注入后清空）
	SkillIDs     []int64    `json:"skill_ids,omitempty"`    // 引用的经验（创建时注入 prompt）
	KBIDs        []int64    `json:"kb_ids,omitempty"`       // 绑定的知识库（K2：execute 时检索注入）
	RiskLevel    string     `json:"risk_level,omitempty"`   // I29: low|medium|high（审批分级）
	HandoffCount int        `json:"-"`
	MaxHandoffs  int        `json:"-"`
	RetryCount   int        `json:"-"`
	MaxRetries   int        `json:"-"`
	VisibleAfter time.Time  `json:"-"`
	Result       string     `json:"result,omitempty"`
	Error        string     `json:"error,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	StartedAt    *time.Time `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
}

func (t *Task) BlockedBy() []int64 { return t.DependsOn }

type StepKind string

const (
	StepLLM     StepKind = "llm"
	StepTool    StepKind = "tool"
	StepHandoff StepKind = "handoff"
	StepGate    StepKind = "gate"
)

type RunStep struct {
	Seq           int64          `json:"seq"`
	ParentSeq     int64          `json:"parent_seq,omitempty"`    // I17：父步 seq（循环观察步挂 decide 步下；0=顶层）
	Deterministic bool           `json:"deterministic,omitempty"` // I11：确定性步（tool 调用——重试可结果重放）
	Replay        bool           `json:"replay,omitempty"`        // I11：本次为重放（观察来自已记录结果，未真实调用）
	Kind          StepKind       `json:"kind"`
	Name          string         `json:"name"`
	Input         map[string]any `json:"input,omitempty"`
	Output        map[string]any `json:"output,omitempty"`
	Note          string         `json:"note,omitempty"`
	LatencyMS     int64          `json:"latency_ms"`
	Tokens        int            `json:"tokens"`
	CreatedAt     time.Time      `json:"created_at"`
}

type RunStatus string

const (
	RunRunning RunStatus = "running"
	RunDone    RunStatus = "done"
	RunFailed  RunStatus = "failed"
)

type Run struct {
	ID           int64      `json:"id"`
	TaskID       int64      `json:"task_id"`
	AgentID      int64      `json:"agent_id"`
	ParentRunID  int64      `json:"parent_run_id,omitempty"` // I17：handoff 链父 run（0=链头）
	AgentVersion int        `json:"agent_version,omitempty"` // I11：执行时的 agent 版本（跨版本续跑拒绝的依据）
	SessionID    string     `json:"session_id,omitempty"`    // I34：外部 agent 会话 ID（CC 续跑）
	Conversation int64      `json:"conversation_id,omitempty"`
	Status       RunStatus  `json:"status"`
	TotalTokens  int        `json:"total_tokens"`
	CostUSD      float64    `json:"cost_usd"`
	Error        string     `json:"error,omitempty"`
	StartedAt    time.Time  `json:"started_at"`
	FinishedAt   *time.Time `json:"finished_at"`
	Steps        []RunStep  `json:"steps,omitempty"`
	Citations    []Citation `json:"citations,omitempty"` // A：知识引用溯源（本次 run 给模型看了哪些 KB 分段）
}

// Citation 知识引用溯源（A）：本次 run 检索注入给模型看的 KB 分段——「回答用了哪段知识」可审计。
type Citation struct {
	KBID    int64  `json:"kb_id"`
	KBName  string `json:"kb_name"`
	DocID   int64  `json:"doc_id"`
	DocName string `json:"doc_name"`
	Seq     int    `json:"seq"`
	Score   int    `json:"score,omitempty"`
}

type Conversation struct {
	ID        int64     `json:"id"`
	AgentID   int64     `json:"agent_id"`
	AgentName string    `json:"agent_name,omitempty"`
	Title     string    `json:"title"`
	Mode      string    `json:"mode,omitempty"` // single | room（I31 群聊）
	CreatedAt time.Time `json:"created_at"`
}

// ConversationVar 会话持久变量（ADR-0003 M3，Dify conversation.* 等价）：
// 跨轮状态（聊到哪/用户偏好什么）——I6 折叠时注入「已知状态」段，不再因时间线压缩丢失。
type ConversationVar struct {
	Key       string    `json:"key"`
	Value     string    `json:"value"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ConversationSummary 会话列表项（F6 回放数据层）：含消息数与关联 run 数。
type ConversationSummary struct {
	ID           int64     `json:"id"`
	AgentID      int64     `json:"agent_id"`
	AgentName    string    `json:"agent_name,omitempty"`
	Title        string    `json:"title"`
	MessageCount int       `json:"message_count"`
	RunCount     int       `json:"run_count"`
	CreatedAt    time.Time `json:"created_at"`
}

type Message struct {
	ID             int64     `json:"id"`
	ConversationID int64     `json:"conversation_id"`
	Role           string    `json:"role"`                 // user | agent
	AgentName      string    `json:"agent_name,omitempty"` // 群聊：哪个人格在说（I31）
	Content        string    `json:"content"`
	CreatedAt      time.Time `json:"created_at"`
}

type UsageEvent struct {
	ID               int64     `json:"id"`
	AgentID          int64     `json:"agent_id"`
	AgentName        string    `json:"agent_name,omitempty"`
	Model            string    `json:"model"`
	Purpose          string    `json:"purpose,omitempty"` // F18-a：execute | chat | judge | review（路由可观测维度）
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	Requests         int       `json:"requests"`
	CreatedAt        time.Time `json:"created_at"`
}

// ---- 评测 ----

type EvalDataset struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Version     int       `json:"version"` // I40：cases 变更自增
	Description string    `json:"description"`
	CaseCount   int       `json:"cases"`
	CreatedAt   time.Time `json:"created_at"`
}

type EvalCase struct {
	ID        int64          `json:"id"`
	DatasetID int64          `json:"dataset_id"`
	Input     string         `json:"input"`
	Expected  map[string]any `json:"expected"` // 评分要点 points []string、threshold int
}

type EvalRun struct {
	ID             int64       `json:"id"`
	DatasetID      int64       `json:"dataset_id"`
	AgentID        int64       `json:"agent_id"`
	DatasetVersion int         `json:"dataset_version,omitempty"` // I40：评测时的数据集版本（compare 对齐依据）
	Status         string      `json:"status"`                    // running | done | failed
	ScoreAvg       float64     `json:"score_avg"`
	PassRate       float64     `json:"pass_rate"`
	Report         *EvalReport `json:"report,omitempty"`
	CreatedAt      time.Time   `json:"created_at"`
}

// Prescription RSI 处方（F17）：评测驱动的 system_prompt 改进建议（应用走版本管理可回滚）。
type Prescription struct {
	Diagnosis            string `json:"diagnosis"`
	SystemPromptAddition string `json:"system_prompt_addition"`
	Rationale            string `json:"rationale"`
	BasedOnEval          int64  `json:"based_on_eval"`
	FailureCases         int    `json:"failure_cases"`
}

type EvalReport struct {
	Cases        []EvalCaseResult `json:"cases"`
	ScoreAvg     float64          `json:"score_avg"`
	PassRate     float64          `json:"pass_rate"`
	Prescription *Prescription    `json:"prescription,omitempty"` // F17 RSI 处方（additive）
}

type EvalCaseResult struct {
	CaseID       int64  `json:"case_id"`
	Score        int    `json:"score"`
	Pass         bool   `json:"pass"`
	JudgeComment string `json:"judge_comment"`
}

// AgentVersion Agent 配置的不可变版本快照（F2）。版本链只前进：回滚=用旧快照覆盖配置+发布新版本。
type AgentVersion struct {
	ID        int64          `json:"id"`
	AgentID   int64          `json:"agent_id"`
	Version   int            `json:"version"`
	Config    map[string]any `json:"config"`
	Note      string         `json:"note"`
	CreatedAt time.Time      `json:"created_at"`
}

// Automation 自动化规则：按 cron 表达式周期性创建任务（对齐 Multica/Orca 的自动化心智）。
type Automation struct {
	ID        int64      `json:"id"`
	AgentID   int64      `json:"agent_id"`
	AgentName string     `json:"agent_name,omitempty"`
	Name      string     `json:"name"`
	CronExpr  string     `json:"cron_expr"`
	Title     string     `json:"title"`
	Prompt    string     `json:"prompt"`
	Priority  int        `json:"priority"`
	KBIDs     []int64    `json:"kb_ids,omitempty"` // 绑定知识库（K2：定时建任务检索注入）
	Enabled   bool       `json:"enabled"`
	LastRun   *time.Time `json:"last_run"`
	NextRun   *time.Time `json:"next_run"`
	CreatedAt time.Time  `json:"created_at"`
}

// Artifact 任务产物：报告/补丁/diff/数据文件等落盘产出（对标 Orca artifacts）。
type Artifact struct {
	ID        int64     `json:"id"`
	TaskID    int64     `json:"task_id"`
	RunID     int64     `json:"run_id"`
	Kind      string    `json:"kind"` // report | patch | diff | data | log
	Name      string    `json:"name"`
	MimeType  string    `json:"mime_type"`
	Size      int       `json:"size"`
	Content   string    `json:"content,omitempty"` // 列表不带，详情带
	CreatedAt time.Time `json:"created_at"`
}

// Workspace 执行环境：任务绑定的独立工作目录（对标 Multica worktree / Orca folder context）。
type Workspace struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	RootPath      string    `json:"root_path"`
	Branch        string    `json:"branch"`
	Note          string    `json:"note"`
	Status        string    `json:"status"`                   // active | archived
	RuntimeStatus string    `json:"runtime_status,omitempty"` // I16：provisioning | ready | degraded（与健康语义正交）
	RuntimeNote   string    `json:"runtime_note,omitempty"`   // I16：最近一次探测原因
	CreatedAt     time.Time `json:"created_at"`
}

// Skill 经验沉淀：任务完成后固化的可复用 SOP/要点，创建任务时可引用注入（对标 Multica compound skills）。
type Skill struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Content    string    `json:"content"`
	Tags       []string  `json:"tags"`
	UsageCount int       `json:"usage_count"`
	SourceTask int64     `json:"source_task,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// APIKey 认证凭据（I19）：明文只在创建响应出现一次，库存哈希。
type APIKey struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	KeyHash    string     `json:"-"`
	KeyPrefix  string     `json:"key_prefix"`
	Scopes     string     `json:"scopes"`
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

// Project 项目（Multica 对标）：任务的分组容器，挂 repo 与文档上下文。
type Project struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Repos       []string  `json:"repos"` // 关联仓库（上下文）
	CreatedAt   time.Time `json:"created_at"`
}

// TaskComment 任务评论线程（Multica 对标）：人/agent 在任务下讨论，@agent 唤醒。
type TaskComment struct {
	ID         int64     `json:"id"`
	TaskID     int64     `json:"task_id"`
	AuthorType string    `json:"author_type"` // member | agent
	AuthorName string    `json:"author_name"`
	Content    string    `json:"content"`
	CreatedAt  time.Time `json:"created_at"`
}

// Squad 小队（I30，对标 Multica squads）：leader（必为 agent）+ 混编成员。
// 任务分给 squad 只唤醒 leader；leader 读 Roster 动态决策转派。
type Squad struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description"`
	LeaderID     int64     `json:"leader_id"` // 必为 agent
	Instructions string    `json:"instructions"`
	CreatedAt    time.Time `json:"created_at"`
}

// SquadMember 成员（agent 或人——人暂作占位记录不参与执行）。
type SquadMember struct {
	ID         int64  `json:"id"`
	SquadID    int64  `json:"squad_id"`
	MemberType string `json:"member_type"` // agent | human
	MemberID   int64  `json:"member_id"`
	Role       string `json:"role"`
}

// Webhook 事件订阅出站配置（I7）：任务/agent 事件回调客户系统 URL。
type Webhook struct {
	ID     int64    `json:"id"`
	Name   string   `json:"name"`
	URL    string   `json:"url"`
	Secret string   `json:"secret,omitempty"` // HMAC 密钥（明文仅创建响应返回）
	Events []string `json:"events"`           // 订阅事件 kinds；"*"=全部
	Active bool     `json:"active"`
	// I7 第 2 轮：投递观测
	LastStatus     string     `json:"last_status,omitempty"` // ok | http 500 | 投递失败: ...（尾部截断）
	LastDeliveryAt *time.Time `json:"last_delivery_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// KnowledgeBase 知识库（KB）：文档集管理与检索（K 系列）。
type KnowledgeBase struct {
	ID          int64     `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	DocCount    int       `json:"doc_count"`
	CreatedAt   time.Time `json:"created_at"`
}

// KBDoc 知识库文档：原文全文保存，检索时按分段召回。
type KBDoc struct {
	ID        int64     `json:"id"`
	KBID      int64     `json:"kb_id"`
	Name      string    `json:"name"`
	Content   string    `json:"content,omitempty"` // 详情带全文，列表不带
	Chunks    int       `json:"chunks,omitempty"`  // 分段数（列表聚合）
	CreatedAt time.Time `json:"created_at"`
}

// KBChunk 检索命中分段。
type KBChunk struct {
	ID      int64  `json:"id"`
	DocID   int64  `json:"doc_id"`
	KBID    int64  `json:"kb_id"`
	Seq     int    `json:"seq"`
	Content string `json:"content"`
	DocName string `json:"doc_name,omitempty"` // 检索结果联表带出
	Score   int    `json:"score,omitempty"`    // 关键词命中计分
}

// Memory agent 长期记忆（ADR-0003）：陈述性事实（知道什么）——与 Skills（操作性 SOP）互补。
// 写入铁律：不静默写入（抽取走草稿+人审）；注入铁律：确定性注入（预算上限，不跑 LLM）。
type Memory struct {
	ID          int64      `json:"id"`
	AgentID     int64      `json:"agent_id"`
	Scope       string     `json:"scope"`   // agent | global
	Kind        string     `json:"kind"`    // fact | preference | decision
	Content     string     `json:"content"` // 一句话陈述
	SourceRunID int64      `json:"source_run_id,omitempty"`
	Status      string     `json:"status"` // draft | active | expired
	CreatedAt   time.Time  `json:"created_at"`
	ApprovedAt  *time.Time `json:"approved_at,omitempty"`
}

// SSE 事件
type Event struct {
	Seq       int64     `json:"seq"`
	Kind      string    `json:"kind"` // task.update | agent.update | run.step | eval.update
	Data      any       `json:"data"`
	CreatedAt time.Time `json:"created_at"`
}
