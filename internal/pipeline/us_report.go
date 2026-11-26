package pipeline

import (
	"sort"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/analysis"
	"github.com/SilenWang/patentlint-go/internal/contract"
	"github.com/SilenWang/patentlint-go/internal/patent"
)

// US report assembly, mirrors AnalysisResult._to_us_report_data. Emission
// order is the contract (ADR-149): spec structure -> spec content -> claims
// structure -> claims cross-jurisdiction -> claims §112 -> abstract ->
// drawings.

func (r *Result) usSpecificationChecks() []contract.CheckItem {
	checks := []contract.CheckItem{}

	// --- Group 1: spec structure ---
	if r.HasTrackedChanges {
		checks = append(checks, analysis.NewCheck("amend",
			"Document contains tracked changes (revisions). Accept or reject all changes before filing.",
			"check.spec.trackedChanges.amend").
			Diag(analysis.Obj(
				analysis.S("reason_code", "tracked_changes_present"),
				analysis.I("total_paragraphs", r.ParagraphCount),
				analysis.I("total_claims", r.TotalClaims()),
			)).Item())
	}

	checks = append(checks, r.RequiredSectionsChecks...)

	if r.ParagraphCount == 0 && r.LikelyPatent {
		checks = append(checks, analysis.NewCheck("verify",
			"No paragraph numbering found in specification.",
			"check.spec.paragraphSequential.missing").
			DetailsKey("details.paragraphNumberingMissing").
			Diag(analysis.Obj(
				analysis.S("reason_code", "no_paragraph_numbering"),
				analysis.I("paragraph_count", r.ParagraphCount),
				analysis.B("likely_patent", r.LikelyPatent),
				analysis.I("total_claims", r.TotalClaims()),
			)).Item())
	} else if !r.ParagraphsSequential {
		checks = append(checks, analysis.NewCheck("amend",
			"Paragraph numbers are not sequential.",
			"check.spec.paragraphSequential.amend").
			Details("First gap at position "+itoa(r.LastSequentialParagraph)).
			DetailsKey("details.firstGapParagraph").
			Params(analysis.Obj(analysis.S("position", itoa(r.LastSequentialParagraph)))).
			Diag(analysis.Obj(
				analysis.I("first_gap_position", r.LastSequentialParagraph),
				analysis.I("total_paragraphs", r.ParagraphCount),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"Paragraph numbers are sequential.",
			"check.spec.paragraphSequential.pass").Item())
	}

	if len(r.MissingEndingParagraphs) > 0 {
		sample := r.MissingEndingParagraphs
		if len(sample) > 10 {
			sample = sample[:10]
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Paragraphs with invalid or missing ending punctuation.",
			"check.spec.paragraphEnding.verify").
			Details("Paragraphs: "+pyStrInts(r.MissingEndingParagraphs)).
			DetailsKey("details.paragraphEnding").
			Params(analysis.Obj(analysis.S("list", pyStrInts(r.MissingEndingParagraphs)))).
			Diag(analysis.Obj(
				analysis.I("flagged_count", len(r.MissingEndingParagraphs)),
				analysis.I("total_paragraphs", r.ParagraphCount),
				analysis.V("flagged_paragraphs_sample", analysis.Ints(sample)),
				analysis.V("first_flagged_paragraph", int64(r.MissingEndingParagraphs[0])),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"All paragraphs have valid ending punctuation.",
			"check.spec.paragraphEnding.pass").Item())
	}

	// --- Group 2: spec content ---
	checks = append(checks, r.NumeralConsistencyChecks...)
	checks = append(checks, analysis.CheckTitle(r.Title)...)

	if r.SequenceListingMismatch {
		checks = append(checks, analysis.NewCheck("amend",
			"SEQ ID NO referenced but no sequence listing statement found.",
			"check.spec.sequenceListing.amend").
			DetailsKey("details.sequenceListingFix").
			Diag(analysis.Obj(
				analysis.S("reason_code", "missing_sequence_statement"),
				analysis.I("paragraph_count", r.ParagraphCount),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No sequence listing mismatch.",
			"check.spec.sequenceListing.pass").Item())
	}

	if r.CrossReferenceCitations != "" {
		checks = append(checks, analysis.NewCheck("verify",
			"Cross-reference section cites related applications.",
			"check.spec.crossReference.verify").
			Details(r.CrossReferenceCitations).
			DetailsKey("details.crossReferenceCitations").
			Params(analysis.Obj(analysis.S("text", r.CrossReferenceCitations))).
			Diag(analysis.Obj(
				analysis.I("citation_charlen", len([]rune(r.CrossReferenceCitations))),
				analysis.S("citation_excerpt", runePrefix(r.CrossReferenceCitations, 60)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No cross-reference citations found.",
			"check.spec.crossReference.pass").Item())
	}

	if r.PriorArtCitations != "" {
		checks = append(checks, analysis.NewCheck("verify",
			"Background section cites prior art.",
			"check.spec.priorArt.verify").
			Details(r.PriorArtCitations).
			DetailsKey("details.priorArtCitations").
			Params(analysis.Obj(analysis.S("text", r.PriorArtCitations))).
			Diag(analysis.Obj(
				analysis.I("citation_charlen", len([]rune(r.PriorArtCitations))),
				analysis.S("citation_excerpt", runePrefix(r.PriorArtCitations, 60)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No prior art citations found in background.",
			"check.spec.priorArt.pass").Item())
	}

	if len(r.ImproperSpecParagraphs) > 0 {
		items := analysis.ParseFormattedPhrases(r.ImproperSpecPhrases, "phrase")
		params := analysis.Obj(analysis.S("list", pyStrInts(r.ImproperSpecParagraphs)))
		if len(items) > 0 {
			params = analysis.Obj(
				analysis.S("list", pyStrInts(r.ImproperSpecParagraphs)),
				analysis.V("flagged_phrases", analysis.PhraseItemsMap(items)),
			)
		}
		sampleParagraphs := r.ImproperSpecParagraphs
		if len(sampleParagraphs) > 5 {
			sampleParagraphs = sampleParagraphs[:5]
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Restrictive wording found in specification paragraphs.",
			"check.spec.restrictiveWording.verify").
			Details("Paragraphs: "+pyStrInts(r.ImproperSpecParagraphs)).
			DetailsKey("details.restrictiveWordingSpec").
			Params(params).
			Diag(analysis.Obj(
				analysis.I("flagged_paragraph_count", len(r.ImproperSpecParagraphs)),
				analysis.V("flagged_phrase_count", countOrNil(len(items))),
				analysis.V("flagged_paragraphs_sample", intsOrNil(sampleParagraphs)),
				analysis.V("flagged_phrases_sample", analysis.PhraseSamples(items, 5)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No restrictive wording found in specification.",
			"check.spec.restrictiveWording.pass").Item())
	}

	checks = append(checks, r.ScopeLimitChecks...)

	hasDrawingIssue := (r.SingleFigure && r.WrongLabelForSingleFigure) ||
		r.ContainsPriorArtInDrawings || !r.FiguresSequential
	drawings := analysis.NewCheck("pass", "Drawings overview.", "check.spec.drawings").
		Details(itoa(r.FiguresCount) + " figure(s) found.").
		DetailsKey("details.figureCount").
		Params(analysis.Obj(analysis.S("count", itoa(r.FiguresCount))))
	if hasDrawingIssue {
		drawings = analysis.NewCheck("verify", "Drawings overview.", "check.spec.drawings").
			Details(itoa(r.FiguresCount) + " figure(s) found.").
			DetailsKey("details.figureCount").
			Params(analysis.Obj(analysis.S("count", itoa(r.FiguresCount)))).
			Diag(analysis.Obj(
				analysis.I("figure_count", r.FiguresCount),
				analysis.B("has_drawing_issue", hasDrawingIssue),
				analysis.B("single_figure", r.SingleFigure),
				analysis.B("wrong_label_for_single_figure", r.WrongLabelForSingleFigure),
				analysis.B("contains_prior_art_in_drawings", r.ContainsPriorArtInDrawings),
				analysis.B("figures_sequential", r.FiguresSequential),
			))
	}
	checks = append(checks, drawings.Item())
	return checks
}

func (r *Result) usClaimsChecks() []contract.CheckItem {
	checks := []contract.CheckItem{}

	// --- G4: claims structure ---
	if !r.ClaimsSequential {
		checks = append(checks, analysis.NewCheck("amend",
			"Claim numbers are not sequential.",
			"check.claims.sequential.amend").
			Details("First gap at position "+itoa(r.LastSequentialClaim)).
			DetailsKey("details.firstGapClaim").
			Params(analysis.Obj(analysis.S("position", itoa(r.LastSequentialClaim)))).
			Diag(analysis.Obj(
				analysis.I("first_gap_position", r.LastSequentialClaim),
				analysis.I("total_claims", r.TotalClaims()),
				analysis.B("has_independent", r.IndependentClaimsCount > 0),
				analysis.I("independent_count", r.IndependentClaimsCount),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"Claim numbers are sequential.",
			"check.claims.sequential.pass").Item())
	}

	malformed := analysis.FindMalformedDependencyClaims(r.Claims)
	if len(malformed) > 0 {
		totalDependents := 0
		for _, c := range r.Claims {
			if !c.Independent && len(c.Dependencies) > 0 {
				totalDependents++
			}
		}
		findings := make([]contract.Value, 0, 5)
		for i, cid := range malformed {
			if i >= 5 {
				break
			}
			findings = append(findings, analysis.Obj(
				analysis.I("claim_id", cid),
				analysis.S("preamble", runePrefix(claimText(r.Claims, cid), 80)),
			))
		}
		checks = append(checks, analysis.NewCheck("amend",
			"Dependent claim(s) do not use a recognized cross-reference form (37 CFR 1.75(c); MPEP § 608.01(n)).",
			"check.claims.dependencyFormat.amend").
			Details("Claims: "+pyStrInts(malformed)).
			DetailsKey("details.dependencyFormatClaims").
			Params(analysis.Obj(
				analysis.I("count", len(malformed)),
				analysis.V("claims", analysis.Ints(malformed)),
			)).
			Diag(analysis.Obj(
				analysis.I("flagged_count", len(malformed)),
				analysis.I("total_dependents", totalDependents),
				analysis.I("flagged_claim_id", malformed[0]),
				analysis.V("findings", findings),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"All dependent claims use a recognized cross-reference form.",
			"check.claims.dependencyFormat.pass").Item())
	}

	if len(r.MultipleDependentClaims) > 0 {
		checks = append(checks, analysis.NewCheck("verify",
			"Multiple-dependent claims found - review fees and chained-multi rule (MPEP § 608.01(n); § 112(e)).",
			"check.claims.multipleDependent.verify").
			Details("Claims: "+pyStrInts(r.MultipleDependentClaims)).
			DetailsKey("details.multipleDependentClaims").
			Params(analysis.Obj(analysis.S("list", pyStrInts(r.MultipleDependentClaims)))).
			Diag(analysis.Obj(
				analysis.I("flagged_count", len(r.MultipleDependentClaims)),
				analysis.I("total_claims", len(r.Claims)),
				analysis.V("flagged_claim_id", firstOrNil(r.MultipleDependentClaims)),
				analysis.V("findings", claimFindings(r.Claims, r.MultipleDependentClaims)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No multiple-dependent claims.",
			"check.claims.multipleDependent.pass").Item())
	}

	if len(r.ChainedMultiDepClaims) > 0 {
		checks = append(checks, analysis.NewCheck("amend",
			"Multi-dependent claim depends on another multi-dependent claim (§ 112(e) / MPEP § 608.01(n)).",
			"check.claims.chainedMultiDep.amend").
			Details("Claims: "+pyStrInts(r.ChainedMultiDepClaims)).
			DetailsKey("details.chainedMultiDepClaims").
			Params(analysis.Obj(analysis.S("list", pyStrInts(r.ChainedMultiDepClaims)))).
			Diag(analysis.Obj(
				analysis.I("flagged_count", len(r.ChainedMultiDepClaims)),
				analysis.I("total_claims", len(r.Claims)),
				analysis.V("flagged_claim_id", firstOrNil(r.ChainedMultiDepClaims)),
				analysis.V("findings", claimFindings(r.Claims, r.ChainedMultiDepClaims)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No chained multiple-dependent claims.",
			"check.claims.chainedMultiDep.pass").Item())
	}

	if len(r.SelfDependentClaims) > 0 {
		checks = append(checks, analysis.NewCheck("amend",
			"Self-dependent claims found.",
			"check.claims.selfDependent.amend").
			Details("Claims: "+pyStrInts(r.SelfDependentClaims)).
			DetailsKey("details.selfDependentClaims").
			Params(analysis.Obj(analysis.S("list", pyStrInts(r.SelfDependentClaims)))).
			Diag(analysis.Obj(
				analysis.I("flagged_count", len(r.SelfDependentClaims)),
				analysis.I("total_claims", len(r.Claims)),
				analysis.V("flagged_claim_id", firstOrNil(r.SelfDependentClaims)),
				analysis.V("findings", claimFindings(r.Claims, r.SelfDependentClaims)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No self-dependent claims.",
			"check.claims.selfDependent.pass").Item())
	}

	checks = append(checks, r.TransitionChecks...)

	// --- G5: claims cross-jurisdiction ---
	if len(r.RestrictiveAbsoluteClaims) > 0 {
		items := analysis.ParseFormattedPhrases(r.RestrictiveAbsolutePhrases, "term")
		params := analysis.Obj(analysis.S("list", pyStrInts(r.RestrictiveAbsoluteClaims)))
		if len(items) > 0 {
			params = analysis.Obj(
				analysis.S("list", pyStrInts(r.RestrictiveAbsoluteClaims)),
				analysis.V("flagged_phrases", analysis.PhraseItemsMap(items)),
			)
		}
		sampleClaims := r.RestrictiveAbsoluteClaims
		if len(sampleClaims) > 5 {
			sampleClaims = sampleClaims[:5]
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Restrictive absolutes found in claims.",
			"check.claims.restrictiveAbsolutes.verify").
			Details("Claims: "+pyStrInts(r.RestrictiveAbsoluteClaims)).
			DetailsKey("details.restrictiveAbsolutesClaims").
			Params(params).
			Diag(analysis.Obj(
				analysis.I("flagged_claim_count", len(r.RestrictiveAbsoluteClaims)),
				analysis.V("flagged_phrase_count", countOrNil(len(items))),
				analysis.V("flagged_claims_sample", intsOrNil(sampleClaims)),
				analysis.V("flagged_phrases_sample", analysis.PhraseSamples(items, 5)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No restrictive absolutes found in claims.",
			"check.claims.restrictiveAbsolutes.pass").Item())
	}

	if len(r.IndefiniteWordingClaims) > 0 {
		items := analysis.ParseFormattedPhrases(r.IndefiniteWordingPhrases, "term")
		claimStrs := make([]string, len(r.IndefiniteWordingClaims))
		for i, id := range r.IndefiniteWordingClaims {
			claimStrs[i] = itoa(id)
		}
		claimsStr := strings.Join(claimStrs, ", ")
		params := analysis.Obj(
			analysis.S("list", pyStrInts(r.IndefiniteWordingClaims)),
			analysis.S("claims", claimsStr),
		)
		if len(items) > 0 {
			params.Set("flagged_phrases", analysis.PhraseItemsMap(items))
		}
		sampleClaims := r.IndefiniteWordingClaims
		if len(sampleClaims) > 5 {
			sampleClaims = sampleClaims[:5]
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Indefinite or relative wording found in claim(s) "+claimsStr+".",
			"check.claims.indefiniteWording.verify").
			Details("Claims: "+pyStrInts(r.IndefiniteWordingClaims)).
			DetailsKey("details.indefiniteWordingClaims").
			Params(params).
			Diag(analysis.Obj(
				analysis.I("flagged_claim_count", len(r.IndefiniteWordingClaims)),
				analysis.V("flagged_phrase_count", countOrNil(len(items))),
				analysis.V("flagged_claims_sample", intsOrNil(sampleClaims)),
				analysis.V("flagged_phrases_sample", analysis.PhraseSamples(items, 5)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No indefinite or relative wording found in claims.",
			"check.claims.indefiniteWording.pass").Item())
	}

	checks = append(checks, r.ExcessClaimsChecks...)

	// --- G6: claims § 112 ---
	if len(r.MeansPlusFunctionClaims) > 0 {
		checks = append(checks, analysis.NewCheck("verify",
			"Claims may invoke 35 U.S.C. § 112(f) means-plus-function.",
			"check.claims.meansFunction.verify").
			Details("Claims: "+pyStrInts(r.MeansPlusFunctionClaims)).
			DetailsKey("details.meansFunctionClaims").
			Params(analysis.Obj(analysis.S("list", pyStrInts(r.MeansPlusFunctionClaims)))).
			Diag(analysis.Obj(
				analysis.I("flagged_count", len(r.MeansPlusFunctionClaims)),
				analysis.I("total_claims", len(r.Claims)),
				analysis.V("flagged_claim_id", firstOrNil(r.MeansPlusFunctionClaims)),
				analysis.V("findings", claimFindings(r.Claims, r.MeansPlusFunctionClaims)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No means-plus-function language detected.",
			"check.claims.meansFunction.pass").Item())
	}

	if len(r.AntecedentBasisIssues) > 0 {
		claimIDs := map[int]bool{}
		for _, item := range r.AntecedentBasisIssues {
			for i, k := range item.Keys {
				if k == "claim_id" {
					if n, ok := item.Vals[i].(int64); ok {
						claimIDs[int(n)] = true
					}
				}
			}
		}
		checks = append(checks, analysis.NewCheck("verify",
			"References to verify for antecedent basis.",
			"check.claims.antecedentBasis.verify").
			Details(itoa(len(r.AntecedentBasisIssues))+" references across "+itoa(len(claimIDs))+" claims").
			DetailsKey("details.antecedentBasisTerms").
			Params(analysis.Obj(
				analysis.S("count", itoa(len(r.AntecedentBasisIssues))),
				analysis.S("claims", itoa(len(claimIDs))),
			)).
			Diag(analysis.ExtractAntecedentBasis(r.AntecedentBasisIssues, len(r.Claims))).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No antecedent basis issues detected.",
			"check.claims.antecedentBasis.pass").Item())
	}

	if len(r.UnsupportedTerms) > 0 {
		unique := sortedUniquePhrases(r.UnsupportedTerms)
		sample := unique
		if len(sample) > 10 {
			sample = sample[:10]
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Claim terms to verify for specification support.",
			"checks.spec_support_unsupported_terms").
			Details("Terms: "+strings.Join(sample, ", ")).
			DetailsKey("details.specSupportUnsupported").
			Params(analysis.Obj(analysis.S("count", itoa(len(unique))))).
			Diag(analysis.ExtractSpecSupport(r.UnsupportedTerms, len(r.Claims))).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"All claim terms found in specification.",
			"checks.spec_support_pass").Item())
	}

	checks = append(checks, r.PreambleChecks...)
	checks = append(checks, r.SpecialFormatChecks...)
	checks = append(checks, r.PunctuationChecks...)

	checks = append(checks, analysis.NewCheck("pass",
		"Claims overview.",
		"check.claims.overview").
		Details(itoa(r.IndependentClaimsCount)+" independent, "+itoa(r.DependentClaimsCount)+
			" dependent, "+itoa(r.TotalClaims())+" total").
		DetailsKey("details.claimsOverview").
		Params(analysis.Obj(
			analysis.S("independent", itoa(r.IndependentClaimsCount)),
			analysis.S("dependent", itoa(r.DependentClaimsCount)),
			analysis.S("total", itoa(r.TotalClaims())),
		)).Item())
	return checks
}

func (r *Result) usAbstractChecks() []contract.CheckItem {
	checks := []contract.CheckItem{}
	wc := r.AbstractWordCount
	if wc < 50 || wc > 150 {
		reason := "above"
		if wc < 50 {
			reason = "below"
		}
		checks = append(checks, analysis.NewCheck("amend",
			"Abstract word count ("+itoa(wc)+") is outside the 50-150 range.",
			"check.abstract.wordCount.amend").
			DetailsKey("details.abstractWordCountFix").
			Diag(analysis.Obj(
				analysis.I("word_count", wc),
				analysis.I("lower_threshold", 50),
				analysis.I("upper_threshold", 150),
				analysis.S("reason_code", reason),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"Abstract word count ("+itoa(wc)+") is within the 50-150 range.",
			"check.abstract.wordCount.pass").Item())
	}

	if r.AbstractLegalPhraseologyFormatted != "" {
		unique := dedupeStrings(r.AbstractLegalPhraseologyItems)
		details := strings.TrimSpace(r.AbstractLegalPhraseologyFormatted)
		params := analysis.Obj(analysis.S("text", details))
		if len(unique) > 0 {
			items := make([]analysis.KV, 0, len(unique))
			for _, p := range unique {
				items = append(items, analysis.KV{K: "kind", V: "phrase"}, analysis.KV{K: "token", V: p})
			}
			params = analysis.Obj(
				analysis.S("text", details),
				analysis.V("flagged_phrases", analysis.Items(items...)),
			)
		}
		sample := unique
		if len(sample) > 5 {
			sample = sample[:5]
		}
		sampleVals := make([]contract.Value, 0, len(sample))
		for _, p := range sample {
			sampleVals = append(sampleVals, runePrefix(p, 80))
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Legal phraseology found in abstract.",
			"check.abstract.legalPhraseology.verify").
			Details(details).
			DetailsKey("details.legalPhraseologyAbstract").
			Params(params).
			Diag(analysis.Obj(
				analysis.I("flagged_phrases_charlen", len([]rune(r.AbstractLegalPhraseologyFormatted))),
				analysis.V("flagged_phrase_count", countOrNil(len(unique))),
				analysis.V("flagged_phrases_sample", valsOrNil(sampleVals)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No legal phraseology found in abstract.",
			"check.abstract.legalPhraseology.pass").Item())
	}

	if r.AbstractMeritLanguageFormatted != "" {
		unique := dedupeStrings(r.AbstractMeritLanguageItems)
		details := strings.TrimSpace(r.AbstractMeritLanguageFormatted)
		params := analysis.Obj(analysis.S("text", details))
		if len(unique) > 0 {
			items := make([]analysis.KV, 0, len(unique))
			for _, p := range unique {
				items = append(items, analysis.KV{K: "kind", V: "phrase"}, analysis.KV{K: "token", V: p})
			}
			params = analysis.Obj(
				analysis.S("text", details),
				analysis.V("flagged_phrases", analysis.Items(items...)),
			)
		}
		sample := unique
		if len(sample) > 5 {
			sample = sample[:5]
		}
		sampleVals := make([]contract.Value, 0, len(sample))
		for _, p := range sample {
			sampleVals = append(sampleVals, runePrefix(p, 80))
		}
		checks = append(checks, analysis.NewCheck("verify",
			"Merit or self-referential language found in abstract.",
			"check.abstract.meritLanguage.verify").
			Details(details).
			DetailsKey("details.meritLanguageAbstract").
			Params(params).
			Diag(analysis.Obj(
				analysis.I("flagged_phrases_charlen", len([]rune(r.AbstractMeritLanguageFormatted))),
				analysis.V("flagged_phrase_count", countOrNil(len(unique))),
				analysis.V("flagged_phrases_sample", valsOrNil(sampleVals)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No merit or self-referential language found in abstract.",
			"check.abstract.meritLanguage.pass").Item())
	}

	if r.AbstractHasImpliedPhrase {
		phrases := r.AbstractImpliedPhrases
		var params *contract.OrderedMap
		if len(phrases) > 0 {
			quoted := make([]string, len(phrases))
			for i, p := range phrases {
				quoted[i] = "\"" + p + "\""
			}
			items := make([]analysis.KV, 0, len(phrases))
			for _, p := range phrases {
				items = append(items, analysis.KV{K: "kind", V: "phrase"}, analysis.KV{K: "token", V: p})
			}
			params = analysis.Obj(
				analysis.S("phrases", strings.Join(quoted, ", ")),
				analysis.V("flagged_phrases", analysis.Items(items...)),
			)
		}
		sample := phrases
		if len(sample) > 5 {
			sample = sample[:5]
		}
		sampleVals := make([]contract.Value, 0, len(sample))
		for _, p := range sample {
			sampleVals = append(sampleVals, runePrefix(p, 80))
		}
		checks = append(checks, analysis.NewCheck("amend",
			"Abstract contains implied phrases ('disclosure' or 'provided').",
			"check.abstract.impliedPhrases.amend").
			DetailsKey("details.abstractImpliedPhrasesFix").
			Params(params).
			Diag(analysis.Obj(
				analysis.S("reason_code", "implied_phrase_detected"),
				analysis.V("flagged_phrase_count", countOrNil(len(phrases))),
				analysis.V("flagged_phrases_sample", valsOrNil(sampleVals)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No implied phrases found in abstract.",
			"check.abstract.impliedPhrases.pass").Item())
	}

	if !r.AbstractStructureGood {
		var lastCP contract.Value
		if strings.TrimSpace(r.AbstractText) != "" {
			runes := []rune(r.AbstractText)
			lastCP = int64(runes[len(runes)-1])
		}
		checks = append(checks, analysis.NewCheck("amend",
			"Abstract has extra paragraphs or invalid ending.",
			"check.abstract.structure.amend").
			DetailsKey("details.abstractStructureFix").
			Diag(analysis.Obj(
				analysis.S("reason_code", "bad_structure"),
				analysis.I("abstract_word_count", r.AbstractWordCount),
				analysis.I("abstract_charlen", len([]rune(r.AbstractText))),
				analysis.V("last_char_codepoint", lastCP),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"Abstract is a single paragraph with valid ending.",
			"check.abstract.structure.pass").Item())
	}
	return checks
}

func (r *Result) usDrawingsChecks() []contract.CheckItem {
	checks := []contract.CheckItem{}
	checks = append(checks, analysis.NewCheck("pass",
		itoa(r.FiguresCount)+" figure(s) found.",
		"check.drawings.count").
		Params(analysis.Obj(analysis.S("count", itoa(r.FiguresCount)))).Item())

	if r.SingleFigure && r.WrongLabelForSingleFigure {
		checks = append(checks, analysis.NewCheck("amend",
			"Single-figure patent uses 'FIG. 1' instead of 'The Figure'.",
			"check.drawings.singleFigure.amend").
			DetailsKey("details.singleFigureFix").
			Diag(analysis.Obj(
				analysis.S("reason_code", "wrong_single_figure_label"),
				analysis.I("figure_count", r.FiguresCount),
			)).Item())
	} else if r.SingleFigure {
		checks = append(checks, analysis.NewCheck("pass",
			"Single-figure patent correctly labeled.",
			"check.drawings.singleFigure.pass").Item())
	}

	if r.ContainsPriorArtInDrawings {
		checks = append(checks, analysis.NewCheck("verify",
			"Prior art references found in drawings description.",
			"check.drawings.priorArt.verify").
			DetailsKey("details.drawingsPriorArt").
			Diag(analysis.Obj(
				analysis.S("reason_code", "prior_art_reference_in_drawings"),
				analysis.I("figure_count", r.FiguresCount),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"No prior art references in drawings description.",
			"check.drawings.priorArt.pass").Item())
	}

	if !r.FiguresSequential {
		missingSample := r.FiguresMissing
		if len(missingSample) > 10 {
			missingSample = missingSample[:10]
		}
		violationSample := r.FiguresSuffixViolations
		if len(violationSample) > 10 {
			violationSample = violationSample[:10]
		}
		checks = append(checks, analysis.NewCheck("amend",
			"Figures are not in sequential order.",
			"check.drawings.sequential.amend").
			DetailsKey("details.figuresSequentialFix").
			Params(analysis.Obj(analysis.V("figure_list", analysis.Ints(r.FiguresMissing)))).
			Diag(analysis.Obj(
				analysis.I("missing_count", len(r.FiguresMissing)),
				analysis.I("total_figures", r.FiguresCount),
				analysis.V("missing_figures", intsOrNil(missingSample)),
				analysis.V("first_missing", firstOrNil(r.FiguresMissing)),
				analysis.I("suffix_violations_count", len(r.FiguresSuffixViolations)),
				analysis.V("suffix_violations", mapsOrNil(violationSample)),
			)).Item())
	} else {
		checks = append(checks, analysis.NewCheck("pass",
			"Figures are in sequential order.",
			"check.drawings.sequential.pass").Item())
	}

	checks = append(checks, r.FigureXrefChecks...)
	return checks
}

// --- shared helpers ---

func pyStrInts(xs []int) string {
	parts := make([]string, len(xs))
	for i, n := range xs {
		parts[i] = itoa(n)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func countOrNil(n int) contract.Value {
	if n == 0 {
		return nil
	}
	return int64(n)
}

func intsOrNil(xs []int) contract.Value {
	if len(xs) == 0 {
		return nil
	}
	return analysis.Ints(xs)
}

func firstOrNil(xs []int) contract.Value {
	if len(xs) == 0 {
		return nil
	}
	return int64(xs[0])
}

func mapsOrNil(xs []*contract.OrderedMap) contract.Value {
	if len(xs) == 0 {
		return nil
	}
	out := make([]contract.Value, len(xs))
	for i, m := range xs {
		out[i] = m
	}
	return out
}

func valsOrNil(xs []contract.Value) contract.Value {
	if len(xs) == 0 {
		return nil
	}
	return xs
}

func claimFindings(claims []patent.Claim, ids []int) contract.Value {
	if len(ids) == 0 {
		return nil
	}
	out := make([]contract.Value, 0, 5)
	for i, id := range ids {
		if i >= 5 {
			break
		}
		out = append(out, analysis.Obj(
			analysis.I("claim_id", id),
			analysis.S("preamble", runePrefix(claimText(claims, id), 80)),
		))
	}
	return out
}

func claimText(claims []patent.Claim, id int) string {
	for _, c := range claims {
		if c.ID == id {
			return c.Text
		}
	}
	return ""
}

func dedupeStrings(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		k := strings.ToLower(x)
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, x)
	}
	return out
}

func sortedUniquePhrases(xs []patent.UnsupportedTerm) []string {
	set := map[string]bool{}
	out := []string{}
	for _, ut := range xs {
		set[ut.Phrase] = true
	}
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func runePrefix(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
