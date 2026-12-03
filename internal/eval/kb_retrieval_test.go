package eval

import (
	"testing"

	"github.com/lyonwang/agentfleet/internal/model"
)

func TestScoreRetrievalCase(t *testing.T) {
	hits := []model.KBChunk{
		{DocName: "巡检规程", Content: "磁盘"},
		{DocName: "发布流程", Content: "灰度"},
	}
	if r := ScoreRetrievalCase(hits, "发布流程"); r != 2 {
		t.Fatalf("名次应 2: %d", r)
	}
	if r := ScoreRetrievalCase(hits, "不存在的文档"); r != 0 {
		t.Fatalf("未命中应 0: %d", r)
	}
}

func TestEvaluateRetrieval(t *testing.T) {
	fake := func(query string, topK int) ([]model.KBChunk, error) {
		// 确定性假检索：「灰度」query 把目标文档排第 2；「回滚」排第 1；「无关」不命中
		switch query {
		case "灰度":
			return []model.KBChunk{{DocName: "其他"}, {DocName: "发布流程"}}, nil
		case "回滚":
			return []model.KBChunk{{DocName: "发布流程"}}, nil
		}
		return []model.KBChunk{{DocName: "别的"}}, nil
	}
	rep := EvaluateRetrieval(5, []RetrievalCase{
		{Query: "灰度", ExpectedDoc: "发布流程"},
		{Query: "回滚", ExpectedDoc: "发布流程"},
		{Query: "无关", ExpectedDoc: "发布流程"},
	}, fake)
	if rep.RecallAt1 != 1.0/3 || rep.RecallAtTop != 2.0/3 {
		t.Fatalf("recall 不符: @1=%v @top=%v", rep.RecallAt1, rep.RecallAtTop)
	}
	if rep.AvgRank != 1.5 { // (2+1)/2
		t.Fatalf("平均名次应 1.5: %v", rep.AvgRank)
	}
	if len(rep.Results) != 3 || rep.Results[2].Hit {
		t.Fatalf("逐条结果不符: %+v", rep.Results)
	}
}
