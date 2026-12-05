package main

import "testing"

func TestDeinflect(t *testing.T) {
	tests := []struct {
		in, want string
		rules    rule
	}{
		{"食べなかった", "食べる", ruleV1},
		{"食べさせられなかった", "食べる", ruleV1},
		{"読んでいる", "読む", ruleV5},
		{"行った", "行く", ruleV5},
		{"見ちゃった", "見る", ruleV1},
		{"話しました", "話す", ruleV5},
		{"高くなかった", "高い", ruleAdjI},
		{"来なかった", "来る", ruleVk},
		{"しなかった", "する", ruleVs},
		{"買わない", "買う", ruleV5},
		{"待ってる", "待つ", ruleV5},
		{"飲みたかった", "飲む", ruleV5},
		{"書ければ", "書く", ruleV5},
		{"食べたら", "食べる", ruleV1},
	}
	for _, tt := range tests {
		found := false
		for _, d := range deinflect(tt.in) {
			if d.Term == tt.want && d.Rules == tt.rules {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("deinflect(%q): no %q with rules %b", tt.in, tt.want, tt.rules)
		}
	}
}
