package main

import "strings"

// rule is a bitmask of word classes a term can belong to.
type rule uint16

const (
	ruleV1   rule = 1 << iota // ichidan verb
	ruleV5                    // godan verb
	ruleVk                    // kuru verb
	ruleVs                    // suru verb
	ruleAdjI                  // i-adjective
	ruleTe                    // ends in te-form
	ruleTa                    // ends in past form
)

type transform struct {
	from, to string
	in, out  rule
	reason   string
}

// Deinflection is a candidate dictionary form of a surface string. Rules is
// the word class the dictionary entry must have; zero means the term is the
// unchanged surface form and matches any entry.
type Deinflection struct {
	Term    string
	Rules   rule
	Reasons []string
}

var transforms = buildTransforms()

func buildTransforms() []transform {
	var ts []transform
	add := func(from, to string, in, out rule, reason string) {
		ts = append(ts, transform{from, to, in, out, reason})
	}

	polite := []struct{ suffix, reason string }{
		{"ます", "polite"},
		{"ません", "polite negative"},
		{"ました", "polite past"},
		{"ませんでした", "polite past negative"},
		{"ましょう", "polite volitional"},
		{"まして", "polite te-form"},
	}

	godan := []struct{ u, i, a, e, o, te, ta string }{
		{"う", "い", "わ", "え", "お", "って", "った"},
		{"く", "き", "か", "け", "こ", "いて", "いた"},
		{"ぐ", "ぎ", "が", "げ", "ご", "いで", "いだ"},
		{"す", "し", "さ", "せ", "そ", "して", "した"},
		{"つ", "ち", "た", "て", "と", "って", "った"},
		{"ぬ", "に", "な", "ね", "の", "んで", "んだ"},
		{"ぶ", "び", "ば", "べ", "ぼ", "んで", "んだ"},
		{"む", "み", "ま", "め", "も", "んで", "んだ"},
		{"る", "り", "ら", "れ", "ろ", "って", "った"},
	}
	for _, g := range godan {
		for _, p := range polite {
			add(g.i+p.suffix, g.u, 0, ruleV5, p.reason)
		}
		add(g.a+"ない", g.u, ruleAdjI, ruleV5, "negative")
		add(g.a+"ず", g.u, 0, ruleV5, "negative (zu)")
		add(g.ta, g.u, ruleTa, ruleV5, "past")
		add(g.te, g.u, ruleTe, ruleV5, "te-form")
		add(g.e+"ば", g.u, 0, ruleV5, "conditional")
		add(g.o+"う", g.u, 0, ruleV5, "volitional")
		add(g.e, g.u, 0, ruleV5, "imperative")
		add(g.e+"る", g.u, ruleV1, ruleV5, "potential")
		add(g.a+"れる", g.u, ruleV1, ruleV5, "passive")
		add(g.a+"せる", g.u, ruleV1, ruleV5, "causative")
		add(g.i+"たい", g.u, ruleAdjI, ruleV5, "want")
		add(g.i, g.u, 0, ruleV5, "masu stem")
	}
	for _, k := range []string{"行", "い"} {
		add(k+"って", k+"く", ruleTe, ruleV5, "te-form")
		add(k+"った", k+"く", ruleTa, ruleV5, "past")
	}

	for _, p := range polite {
		add(p.suffix, "る", 0, ruleV1, p.reason)
	}
	add("ない", "る", ruleAdjI, ruleV1, "negative")
	add("ず", "る", 0, ruleV1, "negative (zu)")
	add("た", "る", ruleTa, ruleV1, "past")
	add("て", "る", ruleTe, ruleV1, "te-form")
	add("れば", "る", 0, ruleV1, "conditional")
	add("よう", "る", 0, ruleV1, "volitional")
	add("ろ", "る", 0, ruleV1, "imperative")
	add("よ", "る", 0, ruleV1, "imperative")
	add("られる", "る", ruleV1, ruleV1, "passive/potential")
	add("れる", "る", ruleV1, ruleV1, "potential")
	add("させる", "る", ruleV1, ruleV1, "causative")
	add("たい", "る", ruleAdjI, ruleV1, "want")
	add("", "る", 0, ruleV1, "masu stem")

	for _, k := range []struct{ i, o, u string }{{"き", "こ", "く"}, {"来", "来", "来"}} {
		dict := k.u + "る"
		for _, p := range polite {
			add(k.i+p.suffix, dict, 0, ruleVk, p.reason)
		}
		add(k.o+"ない", dict, ruleAdjI, ruleVk, "negative")
		add(k.i+"た", dict, ruleTa, ruleVk, "past")
		add(k.i+"て", dict, ruleTe, ruleVk, "te-form")
		add(k.u+"れば", dict, 0, ruleVk, "conditional")
		add(k.o+"よう", dict, 0, ruleVk, "volitional")
		add(k.o+"い", dict, 0, ruleVk, "imperative")
		add(k.o+"られる", dict, ruleV1, ruleVk, "passive/potential")
		add(k.o+"れる", dict, ruleV1, ruleVk, "potential")
		add(k.o+"させる", dict, ruleV1, ruleVk, "causative")
		add(k.i+"たい", dict, ruleAdjI, ruleVk, "want")
	}

	for _, p := range polite {
		add("し"+p.suffix, "する", 0, ruleVs, p.reason)
	}
	add("しない", "する", ruleAdjI, ruleVs, "negative")
	add("せず", "する", 0, ruleVs, "negative (zu)")
	add("した", "する", ruleTa, ruleVs, "past")
	add("して", "する", ruleTe, ruleVs, "te-form")
	add("すれば", "する", 0, ruleVs, "conditional")
	add("しよう", "する", 0, ruleVs, "volitional")
	add("しろ", "する", 0, ruleVs, "imperative")
	add("せよ", "する", 0, ruleVs, "imperative")
	add("される", "する", ruleV1, ruleVs, "passive")
	add("させる", "する", ruleV1, ruleVs, "causative")
	add("したい", "する", ruleAdjI, ruleVs, "want")

	add("く", "い", 0, ruleAdjI, "adverbial")
	add("くて", "い", ruleTe, ruleAdjI, "te-form")
	add("かった", "い", ruleTa, ruleAdjI, "past")
	add("くない", "い", ruleAdjI, ruleAdjI, "negative")
	add("ければ", "い", 0, ruleAdjI, "conditional")
	add("さ", "い", 0, ruleAdjI, "noun")
	add("そう", "い", 0, ruleAdjI, "seemingly")
	add("すぎる", "い", ruleV1, ruleAdjI, "too much")

	add("ている", "て", ruleV1, ruleTe, "progressive")
	add("てる", "て", ruleV1, ruleTe, "progressive")
	add("でいる", "で", ruleV1, ruleTe, "progressive")
	add("でる", "で", ruleV1, ruleTe, "progressive")
	add("ておく", "て", ruleV5, ruleTe, "in advance")
	add("とく", "て", ruleV5, ruleTe, "in advance")
	add("てしまう", "て", ruleV5, ruleTe, "completion")
	add("でしまう", "で", ruleV5, ruleTe, "completion")
	add("ちゃう", "て", ruleV5, ruleTe, "completion")
	add("じゃう", "で", ruleV5, ruleTe, "completion")
	add("たら", "た", 0, ruleTa, "conditional")
	add("だら", "だ", 0, ruleTa, "conditional")
	add("たり", "た", 0, ruleTa, "tari")
	add("だり", "だ", 0, ruleTa, "tari")

	return ts
}

// deinflect returns s itself followed by every dictionary form it could be an
// inflection of, following chains such as 食べさせられなかった → 食べる.
func deinflect(s string) []Deinflection {
	results := []Deinflection{{Term: s}}
	seen := map[string]bool{}
	for i := 0; i < len(results); i++ {
		cur := results[i]
		for _, t := range transforms {
			if cur.Rules != 0 && cur.Rules&t.in == 0 {
				continue
			}
			if !strings.HasSuffix(cur.Term, t.from) || len(cur.Term) == len(t.from) && t.to == "" {
				continue
			}
			term := strings.TrimSuffix(cur.Term, t.from) + t.to
			key := term + "\x00" + string(rune(t.out))
			if seen[key] {
				continue
			}
			seen[key] = true
			results = append(results, Deinflection{
				Term:    term,
				Rules:   t.out,
				Reasons: append([]string{t.reason}, cur.Reasons...),
			})
		}
	}
	return results
}

// posRules maps an entry's part-of-speech labels to deinflection rules.
func posRules(entry FtsDict) rule {
	var r rule
	check := func(pos string) {
		p := strings.ToLower(pos)
		switch {
		case strings.Contains(p, "ichidan"):
			r |= ruleV1
		case strings.Contains(p, "godan"):
			r |= ruleV5
		case strings.Contains(p, "kuru verb"):
			r |= ruleVk
		case strings.Contains(p, "suru verb"):
			r |= ruleVs
		case strings.Contains(p, "keiyoushi"):
			r |= ruleAdjI
		}
	}
	for _, p := range entry.Pos {
		check(p)
	}
	for _, g := range entry.Groups {
		for _, p := range g.Pos {
			check(p)
		}
	}
	return r
}
