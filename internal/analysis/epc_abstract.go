package analysis

import (
	"strings"

	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/pystr"
	"github.com/SilenWang/patentlint-go/internal/rx"
)

// EPC abstract checks (G7), mirrors patentlint.analysis.epc_abstract.

const (
	epcAbstractMin = 50
	epcAbstractMax = 150
)

// enStopwords is the short English stop-word list used for title/abstract
// content-word overlap.
var enStopwords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true,
	"for": true, "of": true, "in": true, "on": true, "to": true, "with": true,
	"from": true, "by": true, "at": true, "as": true, "is": true, "are": true,
	"was": true, "were": true, "be": true, "been": true, "being": true,
	"this": true, "that": true, "these": true, "those": true, "it": true,
	"its": true, "such": true, "more": true, "any": true, "some": true,
	"all": true, "each": true, "having": true, "comprising": true,
	"comprises": true, "comprise": true, "including": true, "includes": true,
	"include": true, "thereof": true, "wherein": true, "said": true,
}

var (
	abstractClaimRef = rx.MustCompile(`\bclaims?\s+\d+(?:\s*(?:to|and|or|[\-,–])\s*\d+)*`, rx.IgnoreCase)
	titleWordRe      = rx.MustCompile(`[A-Za-z]{4,}`)
)

// titleContentWords extracts content-bearing words for overlap matching.
func titleContentWords(title string) []string {
	if title == "" {
		return []string{}
	}
	out := []string{}
	for _, w := range titleWordRe.FindStringAll(pystr.Lower(title)) {
		if !enStopwords[w] {
			out = append(out, w)
		}
	}
	return out
}

// CheckAbstractWordCountEPC verifies Rule 47(2) EPC word count.
func CheckAbstractWordCountEPC(abstractText string) []contract.CheckItem {
	wordCount := CountWords(abstractText)
	if wordCount == 0 {
		return checked(NewCheck("amend",
			"Abstract is missing or empty.",
			"check.epc.abstract.wordCount.amend").
			Params(Obj(S("count", itoa(wordCount)))).
			Reference("Rule 47(2) EPC").
			Diag(dx(I("word_count", 0))))
	}
	if wordCount > epcAbstractMax {
		return checked(NewCheck("amend",
			"Abstract is "+itoa(wordCount)+" words, exceeding the EPO Guidelines F-II § 2.3 guide of 150 words maximum.",
			"check.epc.abstract.wordCount.amend").
			Params(Obj(S("count", itoa(wordCount)))).
			Reference("Rule 47(2) EPC; EPO Guidelines F-II § 2.3").
			Diag(dx(
				I("word_count", wordCount),
				I("limit", epcAbstractMax),
				I("overage", wordCount-epcAbstractMax),
			)))
	}
	if wordCount < epcAbstractMin {
		return checked(NewCheck("verify",
			"Abstract is "+itoa(wordCount)+" words, below the EPO Guidelines F-II § 2.3 guide of 50 words minimum.",
			"check.epc.abstract.wordCount.verify").
			Params(Obj(S("count", itoa(wordCount)))).
			Reference("Rule 47(2) EPC; EPO Guidelines F-II § 2.3").
			Diag(dx(
				I("word_count", wordCount),
				I("floor", epcAbstractMin),
				I("shortfall", epcAbstractMin-wordCount),
			)))
	}
	return checked(NewCheck("pass",
		"Abstract is "+itoa(wordCount)+" words (within EPO Guidelines F-II § 2.3 range).",
		"check.epc.abstract.wordCount.pass").
		Reference("Rule 47(2) EPC; EPO Guidelines F-II § 2.3").
		Diag(dx(I("word_count", wordCount))))
}

// CheckAbstractStructureEPC verifies Rule 47(2) EPC structure.
func CheckAbstractStructureEPC(abstractText string) []contract.CheckItem {
	if pystr.Strip(abstractText) == "" {
		return checked(NewCheck("pass",
			"No abstract text to check.",
			"check.epc.abstract.structure.pass").
			Reference("Rule 47(2) EPC"))
	}
	body := abstractText
	if strings.HasPrefix(pystr.Upper(body), "ABSTRACT") {
		if idx := strings.Index(body, "\n"); idx >= 0 {
			body = body[idx+1:]
		} else {
			body = ""
		}
	}
	body = pystr.Strip(body)

	issues := []string{}
	paragraphs := []string{}
	for _, p := range strings.Split(body, "\n\n") {
		if pystr.Strip(p) != "" {
			paragraphs = append(paragraphs, p)
		}
	}
	if len(paragraphs) > 1 {
		issues = append(issues, "abstract has "+itoa(len(paragraphs))+" paragraphs (Rule 47(2) practice: single paragraph)")
	}
	implied := DetectImpliedPhrases(body)
	if len(implied) > 0 {
		issues = append(issues, "implied / boilerplate opener(s): "+strings.Join(implied, ", "))
	}
	legal := DetectLegalPhraseologyItems(body)
	if len(legal) > 0 {
		issues = append(issues, "claim-style legal phrase(s): "+strings.Join(legal, ", "))
	}
	merit := DetectMeritLanguageItems(body)
	if len(merit) > 0 {
		issues = append(issues, "merit / self-referential language: "+strings.Join(merit, ", "))
	}

	if len(issues) > 0 {
		detail := strings.Join(issues, "; ")
		return checked(NewCheck("amend",
			"Abstract structure violates Rule 47(2) EPC / Guidelines F-II § 2.3: "+detail+".",
			"check.epc.abstract.structure.amend").
			Params(Obj(S("detail", detail))).
			Details(detail).
			Reference("Rule 47(2) EPC; EPO Guidelines F-II § 2.3").
			Diag(dx(
				I("issue_count", len(issues)),
				I("paragraph_count", len(paragraphs)),
				I("implied_count", len(implied)),
				I("legal_count", len(legal)),
				I("merit_count", len(merit)),
			)))
	}
	return checked(NewCheck("pass",
		"Abstract structure conforms to Rule 47(2) EPC.",
		"check.epc.abstract.structure.pass").
		Reference("Rule 47(2) EPC; EPO Guidelines F-II § 2.3"))
}

// CheckAbstractTitleMatchEPC verifies the abstract names the title's invention
// (Guidelines F-II § 2.3.5).
func CheckAbstractTitleMatchEPC(abstractText, title string) []contract.CheckItem {
	abstractClean := pystr.Strip(abstractText)
	titleClean := pystr.Strip(title)
	if abstractClean == "" || titleClean == "" {
		return checked(NewCheck("pass",
			"Abstract title-match not applicable (title or abstract empty).",
			"check.epc.abstract.titleMatch.pass").
			Reference("EPO Guidelines F-II § 2.3.5"))
	}
	titleWords := titleContentWords(titleClean)
	if len(titleWords) == 0 {
		return checked(NewCheck("pass",
			"Title has no content words to match against.",
			"check.epc.abstract.titleMatch.pass").
			Reference("EPO Guidelines F-II § 2.3.5"))
	}
	abstractLower := pystr.Lower(abstractClean)
	matched := []string{}
	for _, w := range titleWords {
		if strings.Contains(abstractLower, w) {
			matched = append(matched, w)
		}
	}
	if len(matched) > 0 {
		sample := matched
		if len(sample) > 5 {
			sample = sample[:5]
		}
		return checked(NewCheck("pass",
			"Abstract references the title's invention.",
			"check.epc.abstract.titleMatch.pass").
			Reference("EPO Guidelines F-II § 2.3.5").
			Diag(dx(
				I("title_word_count", len(titleWords)),
				I("matched_count", len(matched)),
				V("matched_sample", Strs(sample)),
			)))
	}
	sample := titleWords
	if len(sample) > 5 {
		sample = sample[:5]
	}
	return checked(NewCheck("verify",
		"Abstract may not refer to the invention named in the title (no content-word overlap detected). EPO Guidelines F-II § 2.3.5 ask the abstract to summarize the invention named in the title.",
		"check.epc.abstract.titleMatch.verify").
		Reference("EPO Guidelines F-II § 2.3.5").
		Diag(dx(
			I("title_word_count", len(titleWords)),
			I("matched_count", 0),
			V("title_words_sample", Strs(sample)),
		)))
}

// CheckAbstractClaimReferenceEPC flags claim references in the abstract
// (Guidelines F-II § 2.3.3).
func CheckAbstractClaimReferenceEPC(abstractText string) []contract.CheckItem {
	body := pystr.Strip(abstractText)
	if body == "" {
		return checked(NewCheck("pass",
			"No abstract text to check.",
			"check.epc.abstract.claimReference.pass").
			Reference("EPO Guidelines F-II § 2.3.3"))
	}
	matches := abstractClaimRef.FindAll(body)
	if len(matches) == 0 {
		return checked(NewCheck("pass",
			"Abstract does not reference specific claims.",
			"check.epc.abstract.claimReference.pass").
			Reference("EPO Guidelines F-II § 2.3.3"))
	}
	snippets := []string{}
	sample := make([]contract.Value, 0, 5)
	for i, m := range matches {
		if i >= 5 {
			break
		}
		snippets = append(snippets, m.Text())
		sample = append(sample, m.Text())
	}
	return checked(NewCheck("amend",
		"Abstract references specific claim(s) ("+strings.Join(snippets, ", ")+") - EPO Guidelines F-II § 2.3.3 require the abstract to be self-contained and not cross-reference claims by number.",
		"check.epc.abstract.claimReference.amend").
		Details(strings.Join(snippets, ", ")).
		Reference("EPO Guidelines F-II § 2.3.3").
		Diag(dx(
			I("flagged_count", len(matches)),
			V("matches_sample", sample),
		)))
}

// RunG7AbstractChecks runs the G7 checks in canonical order.
func RunG7AbstractChecks(abstractText, title string) []contract.CheckItem {
	out := []contract.CheckItem{}
	out = append(out, CheckAbstractWordCountEPC(abstractText)...)
	out = append(out, CheckAbstractTitleMatchEPC(abstractText, title)...)
	out = append(out, CheckAbstractClaimReferenceEPC(abstractText)...)
	out = append(out, CheckAbstractStructureEPC(abstractText)...)
	return out
}
