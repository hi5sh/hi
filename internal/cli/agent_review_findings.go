package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Findings and verdicts: read, merged, and ranked.

type reviewRawFinding struct {
	Title      string `json:"title"`
	Severity   string `json:"severity"`
	Confidence string `json:"confidence"`
	File       string `json:"file"`
	Start      int    `json:"start_line"`
	End        int    `json:"end_line"`
	Quote      string `json:"quote"`
	What       string `json:"what"`
	Failure    string `json:"failure"`
	Assumes    string `json:"assumes"`
	Direction  string `json:"direction"`
}

type reviewVerdict struct {
	ID          string `json:"id"`
	Verdict     string `json:"verdict"`
	DuplicateOf string `json:"duplicate_of"`
	Reason      string `json:"reason"`
	Severity    string `json:"severity"`
	Assumes     string `json:"assumes"`
}

func reviewCountResults(data []byte, kind string) (int, error) {
	if kind == "adjudicate" {
		var out struct {
			Verdicts []reviewVerdict `json:"verdicts"`
		}
		if err := json.Unmarshal(data, &out); err != nil {
			return 0, err
		}
		return len(out.Verdicts), nil
	}
	var out struct {
		Findings []reviewRawFinding `json:"findings"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return 0, err
	}
	return len(out.Findings), nil
}

// collectReviewFindings reads every investigation's findings, checks their
// evidence, and groups those on overlapping lines.
func collectReviewFindings(rv *review) {
	rv.Findings = []reviewFinding{}
	n := 0
	for _, run := range rv.Runs {
		if run.Kind != "investigate" || run.State != "done" {
			continue
		}
		data, err := os.ReadFile(reviewStateFile(rv.ID, run.ID+".json"))
		if err != nil {
			continue
		}
		var out struct {
			Findings []reviewRawFinding `json:"findings"`
		}
		if json.Unmarshal(data, &out) != nil {
			continue
		}
		for i, raw := range out.Findings {
			if i == reviewMaxFindings {
				break
			}
			if strings.TrimSpace(raw.Title) == "" && strings.TrimSpace(raw.Failure) == "" {
				continue
			}
			n++
			f := reviewFinding{ID: fmt.Sprintf("c-%d", n), Run: run.ID, Agent: run.Agent, Area: run.Area,
				Title: reviewLine(raw.Title, 200), Severity: reviewSeverity(raw.Severity), Confidence: strings.ToLower(strings.TrimSpace(raw.Confidence)),
				File: raw.File, Start: raw.Start, End: raw.End, Quote: raw.Quote,
				What: strings.TrimSpace(raw.What), Failure: strings.TrimSpace(raw.Failure), Assumes: reviewAssumes(raw.Assumes), Direction: strings.TrimSpace(raw.Direction)}
			checkReviewEvidence(rv.Root, rv.Commit, &f)
			rv.Findings = append(rv.Findings, f)
		}
	}
	groupReviewFindings(rv.Findings)
}

func reviewLine(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if len([]rune(text)) > limit {
		text = string([]rune(text)[:limit-1]) + "…"
	}
	return text
}

var reviewPlainWord = regexp.MustCompile(`^[a-z]+[,.]?$`)

var reviewSeverities = []string{"critical", "high", "medium", "low"}

func reviewSeverity(text string) string {
	text = strings.ToLower(strings.TrimSpace(text))
	switch {
	case slices.Contains(reviewSeverities, text):
		return text
	case text == "med" || text == "moderate":
		return "medium"
	case text == "info" || text == "minor":
		return "low"
	case text == "":
		return ""
	}
	return "medium"
}

func reviewSeverityRank(severity string) int {
	for i, s := range reviewSeverities {
		if s == severity {
			return i
		}
	}
	return len(reviewSeverities)
}

// groupReviewFindings gives findings that point at overlapping lines of one
// file the same group, so their adjudicator sees likely duplicates side by
// side.
func groupReviewFindings(findings []reviewFinding) {
	group := 0
	for i := range findings {
		if findings[i].Group != 0 || findings[i].Evidence == "missing" {
			continue
		}
		group++
		findings[i].Group = group
		for j := i + 1; j < len(findings); j++ {
			a, b := findings[i], findings[j]
			if b.Group == 0 && b.Evidence != "missing" && a.File == b.File && a.Start <= b.End && b.Start <= a.End {
				findings[j].Group = group
			}
		}
	}
	// A group of one isn't a group.
	counts := map[int]int{}
	for _, f := range findings {
		counts[f.Group]++
	}
	for i := range findings {
		if counts[findings[i].Group] < 2 {
			findings[i].Group = 0
		}
	}
}

// planReviewJudges adds the adjudication runs: each finding goes to the
// first judge that didn't raise it, in batches by file.
func planReviewJudges(rv *review) {
	if len(rv.Findings) == 0 || len(rv.Judges) == 0 {
		return
	}
	byJudge := map[string][]reviewFinding{}
	for _, f := range rv.Findings {
		judge := reviewJudgeFor(rv.Judges, f.Agent)
		byJudge[judge] = append(byJudge[judge], f)
	}
	n := 0
	for j, judge := range rv.Judges {
		findings := byJudge[judge]
		if len(findings) == 0 {
			continue
		}
		sort.SliceStable(findings, func(a, b int) bool {
			if findings[a].File != findings[b].File {
				return findings[a].File < findings[b].File
			}
			return findings[a].Start < findings[b].Start
		})
		billing, metered := agentBilling(judge)
		for start := 0; start < len(findings); start += reviewBatch {
			n++
			run := reviewRun{ID: fmt.Sprintf("judge-%d", n), Kind: "adjudicate", Agent: judge, Model: rv.JudgeModels[j], State: "waiting",
				Billing: billing, Metered: metered}
			for _, f := range findings[start:min(start+reviewBatch, len(findings))] {
				run.Batch = append(run.Batch, f.ID)
			}
			rv.Runs = append(rv.Runs, run)
		}
	}
}

// reviewJudgeFor is the judge for a finding raised by agent: the first
// that isn't it, or the first of all when every judge is.
func reviewJudgeFor(judges []string, agent string) string {
	for _, judge := range judges {
		if judge != agent {
			return judge
		}
	}
	return judges[0]
}

// reviewKeepRank orders the findings of one problem by which should stay:
// confirmed with its lines found, then uncertain, unchecked, and rejected.
func reviewKeepRank(f reviewFinding) int {
	switch f.Verdict {
	case "confirmed":
		return 0
	case "uncertain":
		return 1
	case "unchecked":
		return 2
	}
	return 3
}

// reviewAssumes is what a finding assumes, without the "Assumes" agents
// often start it with.
func reviewAssumes(text string) string {
	text = strings.TrimSpace(text)
	for _, prefix := range []string{"it assumes that ", "it assumes ", "assumes that ", "assumes ", "assumption: ", "assumes: "} {
		if len(text) > len(prefix) && strings.EqualFold(text[:len(prefix)], prefix) {
			text = text[len(prefix):]
			// A plain word gets a capital; a name from the code, such as
			// moveCard, is left as it is.
			if word, _, _ := strings.Cut(text, " "); reviewPlainWord.MatchString(word) {
				text = strings.ToUpper(text[:1]) + text[1:]
			}
			break
		}
	}
	return text
}

// settleReview applies the verdicts, then numbers the findings in the
// report's order: confirmed by severity, uncertain, unchecked, rejected,
// and duplicates.
func settleReview(rv *review) {
	verdicts := map[string]reviewVerdict{}
	judges := map[string]string{}
	for _, run := range rv.Runs {
		if run.Kind != "adjudicate" || run.State != "done" {
			continue
		}
		data, err := os.ReadFile(reviewStateFile(rv.ID, run.ID+".json"))
		if err != nil {
			continue
		}
		var out struct {
			Verdicts []reviewVerdict `json:"verdicts"`
		}
		if json.Unmarshal(data, &out) != nil {
			continue
		}
		for _, v := range out.Verdicts {
			if slices.Contains(run.Batch, v.ID) {
				verdicts[v.ID], judges[v.ID] = v, run.Agent
			}
		}
	}
	ids := map[string]bool{}
	for _, f := range rv.Findings {
		ids[f.ID] = true
	}
	// links are the findings each was named the same problem as, both ways.
	links := map[string][]string{}
	for i := range rv.Findings {
		f := &rv.Findings[i]
		if !strings.HasPrefix(f.ID, "c-") {
			continue // settled already
		}
		v, ok := verdicts[f.ID]
		f.Verdict = "unchecked"
		if !ok {
			continue
		}
		f.Judge, f.Reason = judges[f.ID], strings.TrimSpace(v.Reason)
		if severity := reviewSeverity(v.Severity); severity != "" && severity != f.Severity {
			f.JudgeSeverity = severity
		}
		f.JudgeAssumes = reviewAssumes(v.Assumes)
		switch verdict := strings.ToLower(strings.TrimSpace(v.Verdict)); verdict {
		case "confirmed", "uncertain", "rejected":
			f.Verdict = verdict
		case "duplicate":
			// Says it repeats another, but nothing about whether it's true.
			f.Verdict = "uncertain"
		}
		// hi didn't find the quoted lines, so the finding can't be
		// confirmed as written.
		if f.Verdict == "confirmed" && f.Evidence == "missing" {
			f.Verdict = "uncertain"
			f.Reason = strings.TrimSpace(f.Reason + " (hi couldn't find the quoted lines at this commit, so it isn't confirmed.)")
		}
		if other := strings.TrimSpace(v.DuplicateOf); ids[other] && other != f.ID {
			links[f.ID] = append(links[f.ID], other)
			links[other] = append(links[other], f.ID)
		}
	}
	// Findings named as the same problem make a set: one stays, the others
	// become its duplicates. When their checks disagree, the one that stays
	// is uncertain and says so.
	byID := map[string]*reviewFinding{}
	for i := range rv.Findings {
		byID[rv.Findings[i].ID] = &rv.Findings[i]
	}
	done := map[string]bool{}
	for i := range rv.Findings {
		first := rv.Findings[i].ID
		if done[first] || len(links[first]) == 0 {
			continue
		}
		var set []*reviewFinding
		queue := []string{first}
		done[first] = true
		for len(queue) > 0 {
			id := queue[0]
			queue = queue[1:]
			set = append(set, byID[id])
			for _, next := range links[id] {
				if !done[next] {
					done[next] = true
					queue = append(queue, next)
				}
			}
		}
		keep := set[0]
		for _, f := range set[1:] {
			if reviewKeepRank(*f) < reviewKeepRank(*keep) {
				keep = f
			}
		}
		var confirmed, rejected []string
		for _, f := range set {
			switch f.Verdict {
			case "confirmed":
				confirmed = append(confirmed, f.Judge)
			case "rejected":
				rejected = append(rejected, f.Judge)
			}
		}
		for _, f := range set {
			if f == keep {
				continue
			}
			f.OwnVerdict, f.Verdict, f.DuplicateOf = f.Verdict, "duplicate", keep.ID
			if f.Agent != keep.Agent && !slices.Contains(keep.AlsoRaisedBy, f.Agent) {
				keep.AlsoRaisedBy = append(keep.AlsoRaisedBy, f.Agent)
			}
		}
		if len(confirmed) > 0 && len(rejected) > 0 {
			keep.Verdict = "uncertain"
			keep.Reason = strings.TrimSpace(fmt.Sprintf("%s The checks of this problem disagreed: %s confirmed it and %s rejected it.", keep.Reason,
				strings.Join(reviewUnique(confirmed), " and "), strings.Join(reviewUnique(rejected), " and ")))
		}
	}
	order := map[string]int{"confirmed": 0, "uncertain": 1, "unchecked": 2, "rejected": 3, "duplicate": 4}
	sort.SliceStable(rv.Findings, func(a, b int) bool {
		x, y := rv.Findings[a], rv.Findings[b]
		if order[x.Verdict] != order[y.Verdict] {
			return order[x.Verdict] < order[y.Verdict]
		}
		if reviewSeverityRank(x.severity()) != reviewSeverityRank(y.severity()) {
			return reviewSeverityRank(x.severity()) < reviewSeverityRank(y.severity())
		}
		if x.File != y.File {
			return x.File < y.File
		}
		return x.Start < y.Start
	})
	renamed := map[string]string{}
	for i := range rv.Findings {
		f := &rv.Findings[i]
		renamed[f.ID] = fmt.Sprintf("F-%d", i+1)
		f.ID = renamed[f.ID]
		f.Fingerprint = reviewFingerprint(*f, rv.Root, rv.Commit)
	}
	for i := range rv.Findings {
		if old := rv.Findings[i].DuplicateOf; old != "" {
			rv.Findings[i].DuplicateOf = firstNonEmpty(renamed[old], old)
		}
	}
	for i := range rv.Runs {
		for j, id := range rv.Runs[i].Batch {
			if renamed[id] != "" {
				rv.Runs[i].Batch[j] = renamed[id]
			}
		}
	}
	compareReview(rv)
}
