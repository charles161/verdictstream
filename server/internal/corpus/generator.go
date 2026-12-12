package corpus

import (
	"fmt"
	"strings"
)

const (
	PortraitWidthPt   = 612.0
	PortraitHeightPt  = 792.0
	LandscapeWidthPt  = 792.0
	LandscapeHeightPt = 612.0
)

type anchorTemplate struct {
	Page       int
	Section    string
	ClauseCode string
	Heading    string
	Body       string
	RiskLevel  string
	Tags       []string
}

// anchorClauses are high-signal legal and insurance provisions positioned across the 500-page binder
// so hybrid retrieval, citation jumping, and virtualized scrolling traverse the entire packet.
var anchorClauses = []anchorTemplate{
	{
		Page:       1,
		Section:    "Article I - Declarations & Insuring Agreement",
		ClauseCode: "POL-2026-88412 § 1.1",
		Heading:    "Commercial Umbrella & Business Interruption Declarations",
		Body:       "Meridian Commercial Underwriters agrees to indemnify Apex Logistics Holdings Inc. for Direct Physical Loss and resulting Business Interruption up to an aggregate limit of $25,000,000 per occurrence, subject to the sub-limits, waiting period of 48 hours, and Manuscript Endorsements attached hereto for policy term January 1, 2026 through January 1, 2027.",
		RiskLevel:  "material",
		Tags:       []string{"policy", "declarations", "business-interruption", "limit"},
	},
	{
		Page:       7,
		Section:    "Article III - Dependent Property & Contingent Time Element",
		ClauseCode: "POL-2026-88412 § 3.4(a)",
		Heading:    "Contingent Business Interruption Coverage Grant",
		Body:       "This policy extends coverage to actual loss of Business Income sustained due to necessary suspension of operations caused by direct physical damage or scheduled mechanical shutdown at a Tier-1 Dependent Supplier facility listed in Schedule D, provided that the interruption exceeds the 48-hour deductible waiting period.",
		RiskLevel:  "material",
		Tags:       []string{"supply-chain", "dependent-property", "business-interruption"},
	},
	{
		Page:       19,
		Section:    "Article VII - Notice of Occurrence & Proof of Loss",
		ClauseCode: "POL-2026-88412 § 7.2(c)",
		Heading:    "Prompt Written Notice Requirement",
		Body:       "The Insured shall deliver written notice of any occurrence likely to involve this policy as soon as practicable, and in no event later than thirty (30) calendar days after the Risk Manager acquires actual knowledge. Late notice shall not forfeit coverage unless the Underwriter establishes substantial actual prejudice in investigating or defending the claim.",
		RiskLevel:  "critical",
		Tags:       []string{"late-notice", "prejudice", "cal-ins-551", "forfeiture"},
	},
	{
		Page:       42,
		Section:    "Article XIV - Exclusions & Concurrent Causation",
		ClauseCode: "Section 14(b)(ii)",
		Heading:    "Cyber Incident & Supply-Chain Exclusion with Ensuing-Loss Carve-Back",
		Body:       "Section 14(b)(ii) excludes loss caused solely by unauthorized intrusion or malicious software code transmitted across public networks. Notwithstanding the foregoing, this exclusion does NOT apply to ensuing physical breakdown of automated cold-storage refrigeration compressors or resulting Contingent Business Interruption caused by a defective vendor firmware release deployed under authorized maintenance protocols.",
		RiskLevel:  "critical",
		Tags:       []string{"section-14bii", "cyber-exclusion", "supply-chain", "carve-back", "firmware"},
	},
	{
		Page:       68,
		Section:    "Article XVI - Valuation, Coinsurance & Holdback",
		ClauseCode: "POL-2026-88412 § 16.3",
		Heading:    "Replacement Cost Valuation & Depreciation Holdback",
		Body:       "Covered equipment and inventory losses are valued at full Replacement Cost without deduction for depreciation once repairs commence within 180 days. An interim Actual Cash Value payment may withhold recoverable depreciation not exceeding 18 percent pending verified vendor invoices; the 80 percent coinsurance penalty is waived where total insured values were certified by Meridian's pre-binding appraisal.",
		RiskLevel:  "material",
		Tags:       []string{"depreciation", "holdback", "coinsurance", "valuation"},
	},
	{
		Page:       114,
		Section:    "Audit Section 2 - Outage Root Cause Reconstruction",
		ClauseCode: "CLM-99104 § 2.1",
		Heading:    "Forensic Findings on Firmware Patch 4.2 Compressor Seizure",
		Body:       "Meridian's forensic engineering audit confirmed that on February 14, 2026 at 02:18 UTC, an authorized maintenance update (Firmware Patch 4.2) disabled thermal cutoff relays across six primary chillers at the Fresno distribution hub, causing physical impeller seizure and 11.5 days of uninterrupted facility shutdown with zero evidence of external malware or unauthorized cyber intrusion.",
		RiskLevel:  "critical",
		Tags:       []string{"forensic", "firmware", "physical-damage", "section-14bii", "supply-chain"},
	},
	{
		Page:       148,
		Section:    "Audit Section 5 - Business Interruption Quantification",
		ClauseCode: "CLM-99104 § 5.4",
		Heading:    "Verified Per-Day Net Income & Extra Expense Schedule",
		Body:       "Across the 11.5-day restoration period (after subtracting the 48-hour waiting period), audited lost Net Operating Income totaled $4,120,000 and expedited cold-chain rerouting Extra Expense totaled $1,680,000, yielding $5,800,000 in verified time-element loss before applying any disputed Endorsement 7 ($4,500,000) or Manuscript Endorsement #12 ($7,500,000) sub-limit.",
		RiskLevel:  "critical",
		Tags:       []string{"business-interruption", "sub-limit", "endorsement-12", "valuation"},
	},
	{
		Page:       189,
		Section:    "Audit Section 8 - Coinsurance & Depreciation Reconciliation",
		ClauseCode: "CLM-99104 § 8.2",
		Heading:    "Improper Coinsurance Deduction & Holdback Audit Finding",
		Body:       "The claims examiner initially applied a $742,500 coinsurance penalty and a 26 percent ($618,000) depreciation holdback on damaged compressor assemblies. Audit review confirmed that Apex's October 2025 Statement of Values matched Meridian's pre-binding appraisal within 1.4 percent, rendering the coinsurance penalty unsupported under Section 16.3 and capping recoverable depreciation holdback at 18 percent ($427,846).",
		RiskLevel:  "critical",
		Tags:       []string{"depreciation", "holdback", "coinsurance", "audit"},
	},
	{
		Page:       234,
		Section:    "Deposition of Elena Vance (VP Risk Management)",
		ClauseCode: "DEP-VANCE 112:04-113:18",
		Heading:    "Testimony on Notice Timeline & Preservation of Physical Evidence",
		Body:       "Q: Why was formal notice transmitted 39 days after the February 14 outage? A: Our broker emailed Meridian's underwriting desk on February 18 with preliminary logs, while formal claims-portal submission waited for the forensic metallurgy report. Every seized compressor unit, PLC telemetry dump, and chiller log remained sealed in warehouse bay 4 and was delivered intact to Meridian's adjuster on day 41.",
		RiskLevel:  "material",
		Tags:       []string{"late-notice", "prejudice", "deposition", "evidence-preservation"},
	},
	{
		Page:       278,
		Section:    "Deposition of Marcus Chen (Incident Commander)",
		ClauseCode: "DEP-CHEN 204:11-205:22",
		Heading:    "Sworn Confirmation of Authorized Maintenance Deployment",
		Body:       "Q: Did any external threat actor access the SCADA network prior to the chiller shutdown? A: None whatsoever. SHA-256 checksums and VPN audit logs prove Firmware Patch 4.2 was signed by the OEM vendor and pushed by our scheduled maintenance technician during an approved change window. The failure was a thermal-relay logic defect causing direct mechanical burnout.",
		RiskLevel:  "critical",
		Tags:       []string{"firmware", "section-14bii", "cyber-exclusion", "deposition"},
	},
	{
		Page:       312,
		Section:    "Deposition Exhibit C-14 - Broker Binding Correspondence",
		ClauseCode: "EXH-C14 Email 2025-12-19",
		Heading:    "Underwriter Written Confirmation of Endorsement #12 Override",
		Body:       "From: Senior Underwriter D. Patel (Meridian) to Apex Broker: Confirmed that Manuscript Endorsement #12 supersedes standard Form Endorsement 7 and raises the Contingent Business Interruption and Dependent Property sub-limit from $4,500,000 to $7,500,000 in consideration of the additional $148,000 renewal premium wired on December 22, 2025.",
		RiskLevel:  "critical",
		Tags:       []string{"endorsement-12", "sub-limit", "business-interruption", "binding-email"},
	},
	{
		Page:       355,
		Section:    "Statutory Authority - California Insurance Code",
		ClauseCode: "Cal. Ins. Code § 551",
		Heading:    "Notice-Prejudice Doctrine & Burden of Proof on Insurer",
		Body:       "Under California's settled notice-prejudice rule (Campbell v. Allstate Ins. Co., 60 Cal.2d 303; Cal. Ins. Code § 551), an insurer cannot deny coverage based on technical late notice unless the insurer carries the affirmative burden of proving substantial actual prejudice - not mere speculation or passage of days - where physical evidence remained fully preserved.",
		RiskLevel:  "critical",
		Tags:       []string{"cal-ins-551", "late-notice", "prejudice", "precedent"},
	},
	{
		Page:       392,
		Section:    "Precedent Authority - Concurrent Causation & Exclusion Narrowing",
		ClauseCode: "AUTH-CA § 14(b)(ii) Note",
		Heading:    "Strict Construction of Cyber Exclusions & Ensuing Physical Loss",
		Body:       "Exclusionary clauses such as Section 14(b)(ii) are strictly construed against the drafter under contra proferentem. Where an authorized OEM firmware defect triggers physical mechanical seizure and an ensuing-loss carve-back preserves resulting Business Interruption, the efficient proximate cause is covered physical breakdown rather than an excluded hostile cyber attack.",
		RiskLevel:  "critical",
		Tags:       []string{"section-14bii", "concurrent-causation", "contra-proferentem", "cyber-exclusion"},
	},
	{
		Page:       444,
		Section:    "Underwriting File - Executed Manuscript Rider",
		ClauseCode: "Manuscript Endorsement #12",
		Heading:    "Superseding Business Interruption & Supply-Chain Sub-Limit ($7,500,000)",
		Body:       "Effective January 1, 2026, Manuscript Endorsement #12 amends Policy POL-2026-88412 by deleting the $4,500,000 sub-limit in Endorsement 7 and substituting a $7,500,000 per-occurrence sub-limit for Contingent Business Interruption, Dependent Property outage, and Expedited Cold-Chain Extra Expense. All other insuring terms remain unchanged.",
		RiskLevel:  "critical",
		Tags:       []string{"endorsement-12", "sub-limit", "business-interruption", "supply-chain"},
	},
	{
		Page:       476,
		Section:    "Actuarial Loss Reserve Memorandum #LR-2026-09",
		ClauseCode: "RES-2026-09 § 4.2",
		Heading:    "Internal Reserve Adjustment Acknowledging Carve-Back Exposure",
		Body:       "Meridian's Actuarial Committee elevated the case reserve from $2,200,000 to $5,800,000 on May 3, 2026, noting that internal legal counsel rated the Section 14(b)(ii) cyber-exclusion defense below 20 percent likelihood of prevailing given the OEM maintenance logs, preserved hardware, and executed Manuscript Endorsement #12.",
		RiskLevel:  "critical",
		Tags:       []string{"reserve", "section-14bii", "endorsement-12", "bad-faith"},
	},
	{
		Page:       498,
		Section:    "Reinsurance Treaty Cession & Pre-Hearing Summary",
		ClauseCode: "TREATY-2026 § 11.4",
		Heading:    "Statutory Prejudgment Interest & Settlement Authority Ledger",
		Body:       "Summary of undisputed and disputed recovery components: Verified Business Interruption and Extra Expense ($5,800,000 within the $7,500,000 Manuscript Endorsement #12 cap), improperly withheld coinsurance ($742,500), excess depreciation holdback ($190,154 above the 18 percent Section 16.3 ceiling), plus 10 percent statutory prejudgment interest accruing from May 15, 2026.",
		RiskLevel:  "material",
		Tags:       []string{"settlement", "depreciation", "coinsurance", "endorsement-12", "interest"},
	},
}

// PresetQueries returns curated legal and underwriting prompts grounded in the 500-page packet.
func PresetQueries() []PresetQuery {
	return []PresetQuery{
		{
			ID:    "cyber-exclusion",
			Label: "Section 14(b)(ii) Cyber Exclusion",
			Query: "Does Section 14(b)(ii) exclude the supply-chain firmware outage and chiller breakdown?",
		},
		{
			ID:    "sublimit-override",
			Label: "Endorsement #12 Sub-Limit",
			Query: "Does Manuscript Endorsement #12 override the $4.5M Endorsement 7 business interruption sub-limit?",
		},
		{
			ID:    "late-notice",
			Label: "Late Notice & Cal. Ins. Code 551",
			Query: "Can the insurer deny coverage for 39-day late notice under Cal. Ins. Code 551 prejudice rules?",
		},
		{
			ID:    "depreciation-coinsurance",
			Label: "Depreciation Holdback & Coinsurance",
			Query: "Are the $742,500 coinsurance penalty and 26% depreciation holdback valid under Section 16.3?",
		},
	}
}

type docDef struct {
	docID       string
	exhibitCode string
	title       string
	category    string
	startPct    float64
	endPct      float64
	sections    []string
	phrases     []string
	codePrefix  string
}

var exhibitDefs = []docDef{
	{
		docID:       "EXH-A",
		exhibitCode: "Exhibit A",
		title:       "Apex Commercial Umbrella Policy #POL-2026-88412",
		category:    "Insurance Policy",
		startPct:    0.00,
		endPct:      0.22,
		codePrefix:  "POL-2026-88412",
		sections: []string{
			"Article II - Covered Perils & Territorial Limits",
			"Article IV - Schedule of Underlying Primary Policies",
			"Article V - Conditions Precedent & Duties After Loss",
			"Article VIII - Subrogation & Salvage Rights",
			"Article XI - Appraisal & Arbitration Procedure",
			"Article XV - Definitions of Occurrence & Property Damage",
		},
		phrases: []string{
			"The Underwriter agrees that scheduled cold-chain warehouse assets listed on Schedule B carry agreed-value replacement terms without co-insurance adjustment where annual appraisals remain current.",
			"Direct physical alteration of mechanical refrigeration assemblies, compressor bearings, or thermal control relays constitutes covered property damage when triggered during authorized vendor maintenance.",
			"Extra Expense includes reasonable temporary refrigerated transport, third-party cold-storage leasing, and overtime engineering labor incurred solely to reduce the period of restoration.",
			"Any ambiguity between a standard printed policy exclusion and a typed or manuscript endorsement executed for additional premium shall be resolved in favor of the manuscript endorsement.",
			"Subrogation recovery rights accrue only after the Insured has been made whole for verified Business Interruption and Property Damage losses net of the contractual waiting period.",
		},
	},
	{
		docID:       "EXH-B",
		exhibitCode: "Exhibit B",
		title:       "Meridian Forensic Loss Adjuster Report #CLM-99104",
		category:    "Forensic Audit",
		startPct:    0.22,
		endPct:      0.45,
		codePrefix:  "CLM-99104",
		sections: []string{
			"Audit Section 1 - Site Inspection & Chain of Custody",
			"Audit Section 3 - Telemetry & PLC Event Logs",
			"Audit Section 4 - Spoilage & Cold-Chain Mitigation",
			"Audit Section 6 - Vendor Invoice Verification",
			"Audit Section 7 - Expedited Freight & Rerouting Costs",
		},
		phrases: []string{
			"Forensic metallurgical inspection of chillers C-1 through C-6 verified thermal seizure on compressor shaft bearings consistent with continuous overload following relay firmware lockout.",
			"Historical daily gross margin baselines over the trailing 24 months averaged $433,684 per operating day across the Fresno logistics hub, adjusted for Q1 seasonal cold-storage demand.",
			"All 47 third-party emergency freight invoices and backup generator leases were cross-checked against wire receipts and approved purchase orders with less than 0.6 percent billing variance.",
			"Mitigation actions initiated within six hours of failure preserved $3,910,000 in temperature-sensitive pharmaceutical cargo that otherwise would have suffered total spoilage loss.",
			"Equipment replacement lead times were verified directly with OEM parts distributors; interim rental chillers shortened the overall period of restoration by 9.2 calendar days.",
		},
	},
	{
		docID:       "EXH-C",
		exhibitCode: "Exhibit C",
		title:       "Sworn Deposition Transcripts & Witness Exhibits",
		category:    "Deposition Record",
		startPct:    0.45,
		endPct:      0.68,
		codePrefix:  "DEP-26-04192",
		sections: []string{
			"Deposition of Elena Vance (VP Risk Management)",
			"Deposition of Marcus Chen (Incident Commander)",
			"Deposition of Dev Patel (Senior Underwriter)",
			"Deposition of Sarah Alverez (Lead Forensic CPA)",
			"Hearing Exhibit Index & Stipulated Authenticity",
		},
		phrases: []string{
			"Witness testified under oath that broker notice summaries were delivered to the underwriting desk within four business days of the event while engineering root-cause diagnostics proceeded.",
			"Network packet captures, firewall logs, and SIEM alerts confirmed zero inbound anomalies, zero credential compromise, and zero unauthorized lateral movement during the February maintenance window.",
			"Senior Underwriter acknowledged during cross-examination that the $148,000 supplemental premium invoice explicitly referenced increased Contingent Business Interruption capacity.",
			"Forensic CPA confirmed that fixed payroll and continuing facility leases were properly isolated from saved variable utility costs when computing the $4,120,000 net income claim.",
			"Counsel stipulated on the record that Bates-stamped maintenance tickets APEX-000240 through APEX-000265 are authentic business records kept in the regular course of operations.",
		},
	},
	{
		docID:       "EXH-D",
		exhibitCode: "Exhibit D",
		title:       "Statutory & Judicial Precedent Authority Compendium",
		category:    "Legal Authority",
		startPct:    0.68,
		endPct:      0.86,
		codePrefix:  "AUTH-2026",
		sections: []string{
			"Notice-Prejudice Jurisprudence (Cal. Ins. Code § 551)",
			"Efficient Proximate Cause & Concurrent Causation",
			"Contra Proferentem & Manuscript Rider Precedence",
			"Valuation, Holdback & Bad Faith Fee Shifting",
			"Prejudgment Interest on Liquidated Insurance Claims",
		},
		phrases: []string{
			"Where a policy contains both an exclusion and a specific ensuing-loss exception, the insurer bears the burden of proving the loss falls squarely outside the carve-back language.",
			"California courts consistently hold that typed manuscript endorsements negotiated at renewal prevail over conflicting printed boilerplate sub-limits regardless of pagination order.",
			"Prejudice from delayed formal notice cannot be presumed as a matter of law; the insurer must identify concrete lost witnesses, altered scenes, or unavailable forensic evidence.",
			"Under Brandt v. Superior Court and Cal. Civ. Code § 3287(a), unreasonable withholding of undisputed policy benefits exposes the carrier to statutory interest and recoverable fees.",
			"Coinsurance penalties require strict compliance with statutory notice disclosures and cannot be imposed where the underwriter accepted an independent pre-binding valuation schedule.",
		},
	},
	{
		docID:       "EXH-E",
		exhibitCode: "Exhibit E",
		title:       "Underwriting File, Endorsement Riders & Reserve Memos",
		category:    "Underwriting File",
		startPct:    0.86,
		endPct:      1.00,
		codePrefix:  "UW-FILE-2026",
		sections: []string{
			"2026 Renewal Application & Risk Engineering Survey",
			"Manuscript Endorsement #12 Binding Binder",
			"Actuarial Reserve Revision Worksheets",
			"Reinsurance Treaty Notification & Bordereaux",
			"Pre-Hearing Settlement Valuation Ledger",
		},
		phrases: []string{
			"Pre-binding risk engineering inspection rated the Fresno cold-storage facility Tier-1 Protected with redundant diesel backup, quarterly thermography, and automated OEM patch testing.",
			"Renewal pricing worksheet allocated $148,000 specifically to lift the Dependent Property and Contingent Business Interruption ceiling from $4,500,000 to $7,500,000.",
			"Internal claims committee minutes recorded no factual dispute over the 11.5-day outage duration or the reasonableness of expedited cold-chain transport invoices.",
			"Treaty reinsurer acknowledged first-notice bordereaux entry attaching above the $5,000,000 retention layer pending arbitration ruling on the Endorsement #12 sub-limit.",
			"Loss reserve model weighted total indemnity exposure between $5,800,000 and $6,732,654 inclusive of reversed coinsurance deductions and capped depreciation release.",
		},
	},
}

// GenerateCorpus deterministically builds a multi-document legal/insurance corpus of totalPages.
func GenerateCorpus(totalPages int) *Corpus {
	if totalPages < 1 {
		totalPages = 500
	}

	// Map anchor clauses by page (only those within totalPages)
	anchorByPage := make(map[int]anchorTemplate, len(anchorClauses))
	for _, a := range anchorClauses {
		if a.Page <= totalPages {
			anchorByPage[a.Page] = a
		}
	}

	// Build Exhibit document ranges scaled cleanly to totalPages
	docs := make([]Document, len(exhibitDefs))
	for i, def := range exhibitDefs {
		start := int(def.startPct*float64(totalPages)) + 1
		end := int(def.endPct * float64(totalPages))
		if i == 0 {
			start = 1
		} else {
			start = docs[i-1].EndPage + 1
		}
		if i == len(exhibitDefs)-1 || end > totalPages {
			end = totalPages
		}
		if end < start {
			end = start
		}
		docs[i] = Document{
			DocID:       def.docID,
			ExhibitCode: def.exhibitCode,
			Title:       def.title,
			Category:    def.category,
			StartPage:   start,
			EndPage:     end,
			DocketRef:   "26-CV-04192",
		}
	}

	pages := make([]PageSpec, 0, totalPages)
	allClauses := make([]Clause, 0, totalPages*4)

	for p := 1; p <= totalPages; p++ {
		defIdx := 0
		for i, d := range docs {
			if p >= d.StartPage && p <= d.EndPage {
				defIdx = i
				break
			}
		}
		doc := docs[defIdx]
		def := exhibitDefs[defIdx]

		isLandscape := (p%25 == 0)
		wPt, hPt := PortraitWidthPt, PortraitHeightPt
		orientation := "portrait"
		if isLandscape {
			wPt, hPt = LandscapeWidthPt, LandscapeHeightPt
			orientation = "landscape"
		}

		section := def.sections[(p-1)%len(def.sections)]
		anchor, hasAnchor := anchorByPage[p]
		if hasAnchor {
			section = anchor.Section
		}

		bates := fmt.Sprintf("APEX-%06d", p)
		pageSpec := PageSpec{
			Page:        p,
			DocID:       doc.DocID,
			ExhibitCode: doc.ExhibitCode,
			DocTitle:    doc.Title,
			BatesNumber: bates,
			WidthPt:     wPt,
			HeightPt:    hPt,
			Orientation: orientation,
			Section:     section,
			Header:      fmt.Sprintf("DOCKET 26-CV-04192  |  %s: %s", strings.ToUpper(doc.ExhibitCode), doc.Title),
			Footer:      fmt.Sprintf("Bates %s  |  Page %d of %d  |  CONFIDENTIAL ARBITRATION RECORD", bates, p, totalPages),
		}
		if p == 42 || p == 148 || p == 355 || p == 444 {
			pageSpec.Watermark = "KEY EVIDENCE"
		}

		// Layout coordinates matching BOTH PDF writer and OffscreenCanvas Worker renderer
		// Top content starts around y = 0.135 (after running header + section banner)
		// Bottom content ends around y = 0.905 (before footer rule)
		if isLandscape {
			pageSpec.TableRows = buildLandscapeSchedule(p, doc.DocID)
			clauses := buildLandscapeClauses(p, doc, def, section, anchor, hasAnchor)
			pageSpec.Clauses = clauses
			allClauses = append(allClauses, clauses...)
		} else {
			clauses := buildPortraitClauses(p, doc, def, section, anchor, hasAnchor)
			pageSpec.Clauses = clauses
			allClauses = append(allClauses, clauses...)
		}

		pages = append(pages, pageSpec)
	}

	return &Corpus{
		CaseTitle:    "Apex Logistics Holdings Inc. v. Meridian Commercial Underwriters",
		DocketNumber: "26-CV-04192",
		Documents:    docs,
		Pages:        pages,
		Clauses:      allClauses,
	}
}

func buildPortraitClauses(p int, doc Document, def docDef, section string, anchor anchorTemplate, hasAnchor bool) []Clause {
	const count = 4
	clauses := make([]Clause, 0, count)

	// Exact normalized vertical slots on a 612x792 portrait page:
	// Header: 0.00..0.125, Clauses: 4 evenly proportioned blocks from 0.145 to 0.885
	slotTops := [4]float64{0.145, 0.332, 0.519, 0.706}
	slotHeight := 0.168
	leftX := 0.095
	rightX := 0.915

	for idx := 0; idx < count; idx++ {
		cID := fmt.Sprintf("CL-%04d-%d", p, idx+1)
		y0 := slotTops[idx]
		y1 := y0 + slotHeight

		if hasAnchor && idx == 1 {
			lines := wrapText(anchor.Body, 76)
			clauses = append(clauses, Clause{
				ID:          cID,
				DocID:       doc.DocID,
				ExhibitCode: doc.ExhibitCode,
				DocTitle:    doc.Title,
				Page:        p,
				Section:     anchor.Section,
				ClauseCode:  anchor.ClauseCode,
				Heading:     anchor.Heading,
				Body:        anchor.Body,
				Lines:       lines,
				BBox:        BBox{leftX, y0, rightX, y1},
				RiskLevel:   anchor.RiskLevel,
				Tags:        anchor.Tags,
			})
			continue
		}

		phraseA := def.phrases[(p*3+idx)%len(def.phrases)]
		phraseB := def.phrases[(p*5+idx+2)%len(def.phrases)]
		subSec := ((p - 1) % 18) + 1
		code := fmt.Sprintf("%s § %d.%d(%c)", def.codePrefix, subSec, idx+1, 'a'+(p+idx)%4)
		heading := fmt.Sprintf("Record Provision %d.%d - %s", subSec, idx+1, shortSectionTitle(section))
		body := fmt.Sprintf(
			"Paragraph %d.%d (Bates APEX-%06d): %s %s Cross-reference Schedule %c, Line %d, verified against primary ledger entry #%d.",
			subSec, idx+1, p, phraseA, phraseB, 'A'+(p+idx)%5, 10+((p*7+idx*3)%80), 4000+p*11+idx,
		)
		risk := "info"
		if (p+idx)%9 == 0 {
			risk = "material"
		}
		clauses = append(clauses, Clause{
			ID:          cID,
			DocID:       doc.DocID,
			ExhibitCode: doc.ExhibitCode,
			DocTitle:    doc.Title,
			Page:        p,
			Section:     section,
			ClauseCode:  code,
			Heading:     heading,
			Body:        body,
			Lines:       wrapText(body, 76),
			BBox:        BBox{leftX, y0, rightX, y1},
			RiskLevel:   risk,
			Tags:        []string{strings.ToLower(doc.DocID), "record"},
		})
	}
	return clauses
}

func buildLandscapeSchedule(p int, docID string) []TableRow {
	base := (p / 25) * 145000
	return []TableRow{
		{
			Period:      fmt.Sprintf("Day %d-%d", 1+(p%5), 3+(p%5)),
			Category:    "Cold-Storage Business Income Loss",
			ClaimedUSD:  fmt.Sprintf("$%d,400", 820+base/1000),
			AuditedUSD:  fmt.Sprintf("$%d,200", 805+base/1000),
			VarianceUSD: "-$15,200",
			Status:      "Verified",
		},
		{
			Period:      fmt.Sprintf("Day %d-%d", 4+(p%5), 7+(p%5)),
			Category:    "Expedited Cold-Chain Rerouting",
			ClaimedUSD:  fmt.Sprintf("$%d,800", 410+base/2000),
			AuditedUSD:  fmt.Sprintf("$%d,800", 410+base/2000),
			VarianceUSD: "$0",
			Status:      "Verified",
		},
		{
			Period:      fmt.Sprintf("Day %d-%d", 8+(p%5), 11+(p%5)),
			Category:    "Compressor Assembly Replacement",
			ClaimedUSD:  fmt.Sprintf("$%d,500", 540+base/2500),
			AuditedUSD:  fmt.Sprintf("$%d,900", 482+base/2500),
			VarianceUSD: "-$57,600",
			Status:      "Holdback Disputed",
		},
		{
			Period:      "Waiting Period",
			Category:    fmt.Sprintf("48-Hour Deductible (%s)", docID),
			ClaimedUSD:  "-$288,000",
			AuditedUSD:  "-$288,000",
			VarianceUSD: "$0",
			Status:      "Stipulated",
		},
	}
}

func buildLandscapeClauses(p int, doc Document, def docDef, section string, anchor anchorTemplate, hasAnchor bool) []Clause {
	// Landscape 792x612 has an exhibit financial table in top half (0.16..0.52)
	// and two full-width analytical footnote clauses below (0.56..0.72 and 0.74..0.89).
	clauses := make([]Clause, 0, 2)
	tops := [2]float64{0.555, 0.735}
	h := 0.158
	for idx := 0; idx < 2; idx++ {
		cID := fmt.Sprintf("CL-%04d-%d", p, idx+1)
		if hasAnchor && idx == 0 {
			clauses = append(clauses, Clause{
				ID:          cID,
				DocID:       doc.DocID,
				ExhibitCode: doc.ExhibitCode,
				DocTitle:    doc.Title,
				Page:        p,
				Section:     anchor.Section,
				ClauseCode:  anchor.ClauseCode,
				Heading:     anchor.Heading,
				Body:        anchor.Body,
				Lines:       wrapText(anchor.Body, 102),
				BBox:        BBox{0.07, tops[idx], 0.93, tops[idx] + h},
				RiskLevel:   anchor.RiskLevel,
				Tags:        anchor.Tags,
			})
			continue
		}
		phrase := def.phrases[(p+idx*2)%len(def.phrases)]
		code := fmt.Sprintf("SCHED-%03d.%d", p, idx+1)
		heading := fmt.Sprintf("Landscape Schedule %d Footnote %d - Reconciliation Basis", p, idx+1)
		body := fmt.Sprintf(
			"Schedule %d Audit Note %d (%s): %s Totals tie directly to certified general-ledger sub-accounts reconciled under Policy POL-2026-88412 and Manuscript Endorsement #12.",
			p, idx+1, doc.ExhibitCode, phrase,
		)
		clauses = append(clauses, Clause{
			ID:          cID,
			DocID:       doc.DocID,
			ExhibitCode: doc.ExhibitCode,
			DocTitle:    doc.Title,
			Page:        p,
			Section:     section,
			ClauseCode:  code,
			Heading:     heading,
			Body:        body,
			Lines:       wrapText(body, 102),
			BBox:        BBox{0.07, tops[idx], 0.93, tops[idx] + h},
			RiskLevel:   "material",
			Tags:        []string{"schedule", "valuation", strings.ToLower(doc.DocID)},
		})
	}
	return clauses
}

func shortSectionTitle(s string) string {
	if idx := strings.Index(s, " - "); idx >= 0 {
		return s[idx+3:]
	}
	return s
}

func wrapText(text string, maxChars int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		if len(cur)+1+len(w) <= maxChars {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}

// BuildManifest constructs the compact boot manifest for 0.00 CLS reservation.
func (c *Corpus) BuildManifest() Manifest {
	entries := make([]PageManifestEntry, len(c.Pages))
	for i, p := range c.Pages {
		entries[i] = PageManifestEntry{
			Page:        p.Page,
			WidthPt:     p.WidthPt,
			HeightPt:    p.HeightPt,
			DocID:       p.DocID,
			Section:     p.Section,
			Orientation: p.Orientation,
		}
	}
	return Manifest{
		CaseTitle:     c.CaseTitle,
		DocketNumber:  c.DocketNumber,
		TotalPages:    len(c.Pages),
		TotalClauses:  len(c.Clauses),
		PDFPath:       "/api/corpus/pdf",
		Documents:     c.Documents,
		Pages:         entries,
		PresetQueries: PresetQueries(),
	}
}

// BuildSearchIndex builds the compact client-side Worker search index across all pages.
func (c *Corpus) BuildSearchIndex() []SearchIndexItem {
	items := make([]SearchIndexItem, len(c.Clauses))
	for i, cl := range c.Clauses {
		snip := cl.Body
		if len(snip) > 220 {
			snip = snip[:217] + "..."
		}
		items[i] = SearchIndexItem{
			ID:          cl.ID,
			DocID:       cl.DocID,
			ExhibitCode: cl.ExhibitCode,
			Page:        cl.Page,
			ClauseCode:  cl.ClauseCode,
			Section:     cl.Section,
			Heading:     cl.Heading,
			Snippet:     snip,
			BBox:        cl.BBox,
			RiskLevel:   cl.RiskLevel,
		}
	}
	return items
}
