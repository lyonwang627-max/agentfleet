package eval

import "github.com/lyonwang/agentfleet/internal/model"

// ---- KB 检索质量评测（C）：Recall@K——「检索好不好」从感觉变成数字 ----
// 确定性评分（零 LLM）：查询 → 期望命中文档，跑 SearchKB 算名次。
// 数据集可复用评测中心语义（cases = 查询/期望对），改检索器（切词/计分）后重跑即知退化。

// RetrievalCase 一条检索评测：查询词 + 期望命中的文档名（精确匹配 doc_name）。
type RetrievalCase struct {
	Query       string `json:"query"`
	ExpectedDoc string `json:"expected_doc"`
}

// RetrievalResult 单条结果：rank 为期望文档首次出现名次（1-based，0=未进 topK）。
type RetrievalResult struct {
	Query       string `json:"query"`
	ExpectedDoc string `json:"expected_doc"`
	Rank        int    `json:"rank"`
	Hit         bool   `json:"hit"`
}

// RetrievalReport 汇总：recall@1（首名命中率）/ recall@top（topK 命中率）/ 平均名次。
type RetrievalReport struct {
	Top         int               `json:"top"`
	Total       int               `json:"total"`
	RecallAt1   float64           `json:"recall_at_1"`
	RecallAtTop float64           `json:"recall_at_top"`
	AvgRank     float64           `json:"avg_rank"` // 命中样本的平均名次（未命中不计入；无命中=0）
	Results     []RetrievalResult `json:"results"`
}

// ScoreRetrievalCase 单条评分纯函数：期望文档在 hits 中的名次（0=未命中）。
func ScoreRetrievalCase(hits []model.KBChunk, expectedDoc string) int {
	for i, h := range hits {
		if h.DocName == expectedDoc {
			return i + 1
		}
	}
	return 0
}

// EvaluateRetrieval 汇总评测纯函数（store.SearchKB 由调用方注入——eval 不依赖 store）。
func EvaluateRetrieval(top int, cases []RetrievalCase, search func(query string, topK int) ([]model.KBChunk, error)) RetrievalReport {
	rep := RetrievalReport{Top: top, Total: len(cases), Results: make([]RetrievalResult, 0, len(cases))}
	if len(cases) == 0 {
		return rep
	}
	hitCount, firstCount, rankSum := 0, 0, 0
	for _, c := range cases {
		hits, _ := search(c.Query, top)
		rank := ScoreRetrievalCase(hits, c.ExpectedDoc)
		hit := rank > 0
		if hit {
			hitCount++
			rankSum += rank
			if rank == 1 {
				firstCount++
			}
		}
		rep.Results = append(rep.Results, RetrievalResult{Query: c.Query, ExpectedDoc: c.ExpectedDoc, Rank: rank, Hit: hit})
	}
	rep.RecallAt1 = float64(firstCount) / float64(len(cases))
	rep.RecallAtTop = float64(hitCount) / float64(len(cases))
	if hitCount > 0 {
		rep.AvgRank = float64(rankSum) / float64(hitCount)
	}
	return rep
}
