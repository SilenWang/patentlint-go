/* PatentLint PDF export — loaded on demand, versioned and cached separately
   from the analysis core so it can be rolled back on its own.
   Rendering goes through the browser's own PDF engine (print), which keeps CJK
   text in system fonts instead of embedding a 10–14 MB Noto subset. */
(function () {
  "use strict";

  const VERSION = "__PDF_VERSION__";
  const STATUS = { pass: ["Pass", "#e8f2ed", "#1c6b4a"], verify: ["Review", "#faf1df", "#8a5a00"], amend: ["Fix", "#fbeae8", "#a12a20"] };
  const LABEL = { US: "US · USPTO", EPC: "EPC · EPO", CN: "CN · CNIPA", TW: "TW · TIPO" };

  function esc(value) {
    return String(value === undefined || value === null ? "" : value)
      .replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;").replace(/'/g, "&#39;");
  }

  function chip(status) {
    const meta = STATUS[status] || ["Info", "#f2f2ee", "#4b4b45"];
    return '<span class="chip" style="background:' + meta[1] + ";color:" + meta[2] + '">' + meta[0] + "</span>";
  }

  function groupedChecks(report) {
    const groups = [
      ["Specification", report.specification_checks],
      ["Claims", report.claims_checks],
      ["Drawings", report.drawings_checks],
      ["Abstract", report.abstract_checks],
    ];
    const extras = [];
    for (const issue of report.antecedent_basis_issues || []) {
      extras.push({
        status: "verify",
        message: "Claim " + issue.claim_id + " uses “" + (issue.term || issue.reference_form || "") + "” without an earlier introduction.",
      });
    }
    for (const term of report.unsupported_terms || []) {
      extras.push({
        status: "verify",
        message: "Claim " + term.claim_number + " uses “" + term.phrase + "”, which was not found in the supported description.",
      });
    }
    if (extras.length) groups.push(["Advisory findings", extras]);
    return groups;
  }

  function renderHTML(payload) {
    const report = payload.report || {};
    const meta = payload.meta || {};
    const rubric = report.rubric_grade || {};
    const filename = payload.filename || "patent-draft";
    const generated = new Date().toISOString().slice(0, 19).replace("T", " ");
    const checks = groupedChecks(report);
    const fixes = checks.reduce((n, g) => n + g[1].filter((c) => c.status === "amend").length, 0);
    const reviews = checks.reduce((n, g) => n + g[1].filter((c) => c.status === "verify").length, 0);

    const sectionGrades = (rubric.section_grades || []).map((section) =>
      "<tr><td>" + esc(String(section.section).replace(/_/g, " ")) + "</td><td>" +
      (section.applicable === false ? "n/a" : esc(section.score) + " / 100") + "</td><td>" +
      esc(section.fix_count) + " fix · " + esc(section.review_count) + " review · " + esc(section.pass_count) + " pass</td></tr>"
    ).join("");

    const checkHTML = checks.map(([group, items]) => {
      if (!items || !items.length) return "";
      return '<section class="group"><h2>' + esc(group) + "</h2><ul>" + items.map((item) =>
        '<li><div class="check"><div class="check-head">' + chip(item.status) + "<p>" + esc(item.message) + "</p></div>" +
        (item.message_key ? '<p class="key">' + esc(item.message_key) + "</p>" : "") + "</div></li>"
      ).join("") + "</ul></section>";
    }).join("");

    const trees = (report.claim_trees || []).map((tree) =>
      '<section class="group"><h2>' + esc(tree.label) + '</h2><table><thead><tr><th>Claim</th><th>Type</th><th>Chain</th></tr></thead><tbody>' +
      (tree.rows || []).map((row) => "<tr><td>" + esc(row.claim_id) + "</td><td>" + esc(row.claim_type) + '</td><td class="mono">' + esc(row.chain) + "</td></tr>").join("") +
      "</tbody></table></section>"
    ).join("");

    const stats = [
      ["Paragraphs", report.paragraph_count],
      ["Claims", report.total_claims],
      ["Independent", report.independent_count],
      ["Dependent", report.dependent_count],
      ["Figures", report.figure_count],
      ["Abstract words", report.abstract_word_count],
    ].map(([label, value]) => "<div><dt>" + esc(label) + "</dt><dd>" + esc(value) + "</dd></div>").join("");

    const cap = [rubric.cap_reason, rubric.completeness_gap].filter(Boolean).join(" · ");

    return "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><title>" + esc(filename) + " — PatentLint report</title>" +
      "<style>" + PRINT_CSS + "</style></head><body>" +
      '<header class="doc-head"><div><p class="eyebrow">PatentLint · local analysis report</p><h1>' + esc(filename) + "</h1>" +
      '<p class="sub">' + esc(LABEL[report.jurisdiction] || report.jurisdiction) + " · generated " + esc(generated) + " UTC</p></div>" +
      '<div class="grade"><span class="letter">' + esc(rubric.letter || "—") + "</span><span>Score " + esc(rubric.score) + " / 100</span></div></header>" +
      (cap ? '<p class="cap">' + esc(cap) + "</p>" : "") +
      '<dl class="stats">' + stats + "</dl>" +
      '<p class="counts">' + fixes + " fix · " + reviews + " review</p>" +
      (sectionGrades ? "<h2>Section scores</h2><table><thead><tr><th>Section</th><th>Score</th><th>Checks</th></tr></thead><tbody>" + sectionGrades + "</tbody></table>" : "") +
      "<h2>Checks</h2>" + checkHTML + trees +
      '<footer><p>Analysis ran on this device. Report sha256: ' + esc(meta.reportSha256 || "—") + "</p>" +
      "<p>Core " + esc((payload.versions && payload.versions.core && payload.versions.core.version) || "—") +
      " · engine " + esc(meta.build || "—") + " · " + esc(meta.wallMs || meta.elapsedMs || "—") + " ms</p>" +
      "<p>Advisory drafting prompts only — not legal advice.</p></footer>" +
      "</body></html>";
  }

  const PRINT_CSS = `
    @page { size: A4; margin: 18mm 16mm; }
    * { box-sizing: border-box; }
    body { margin: 0; color: #1d1d1a; font: 10.5pt/1.5 "Helvetica Neue", Arial, "Noto Sans SC", "PingFang SC", "Microsoft YaHei", sans-serif; }
    h1 { font-size: 20pt; margin: 2pt 0 4pt; font-weight: 600; }
    h2 { font-size: 11pt; text-transform: uppercase; letter-spacing: .08em; color: #4b4b45; margin: 18pt 0 6pt; }
    .doc-head { display: flex; justify-content: space-between; gap: 16pt; border-bottom: 1.5pt solid #1f5f4d; padding-bottom: 10pt; }
    .eyebrow { margin: 0; font-size: 8pt; letter-spacing: .12em; text-transform: uppercase; color: #6b6b63; }
    .sub { margin: 0; color: #6b6b63; font-size: 9pt; overflow-wrap: anywhere; }
    .grade { text-align: right; white-space: nowrap; }
    .grade .letter { display: block; font-size: 30pt; line-height: 1; color: #1f5f4d; }
    .cap { background: #f5f4f0; padding: 6pt 8pt; border-radius: 3pt; font-size: 9pt; }
    .stats { display: grid; grid-template-columns: repeat(6, 1fr); gap: 6pt; margin: 10pt 0 0; border: 0.5pt solid #e5e3dc; border-radius: 4pt; padding: 8pt; }
    .stats div { margin: 0; }
    .stats dt { font-size: 8pt; color: #6b6b63; }
    .stats dd { margin: 0; font-weight: 600; font-size: 12pt; }
    .counts { font-size: 9pt; color: #4b4b45; }
    table { width: 100%; border-collapse: collapse; font-size: 9pt; margin-bottom: 6pt; }
    th { text-align: left; font-size: 8pt; text-transform: uppercase; letter-spacing: .06em; color: #6b6b63; border-bottom: 0.5pt solid #d3d0c6; padding: 4pt; }
    td { border-bottom: 0.5pt solid #e5e3dc; padding: 4pt; vertical-align: top; }
    .group { break-inside: avoid; }
    .group ul { list-style: none; margin: 0; padding: 0; }
    .group li { border-bottom: 0.5pt solid #e5e3dc; padding: 5pt 0; }
    .check-head { display: flex; gap: 8pt; align-items: flex-start; }
    .check-head p { margin: 0; }
    .key { margin: 2pt 0 0 70pt; font: 7.5pt/1.4 ui-monospace, Menlo, Consolas, monospace; color: #6b6b63; overflow-wrap: anywhere; }
    .chip { display: inline-block; min-width: 54pt; text-align: center; padding: 1.5pt 6pt; border-radius: 99pt; font-size: 7.5pt; font-weight: 600; text-transform: uppercase; letter-spacing: .04em; -webkit-print-color-adjust: exact; print-color-adjust: exact; }
    .mono { font-family: ui-monospace, Menlo, Consolas, monospace; white-space: nowrap; }
    footer { margin-top: 18pt; border-top: 0.5pt solid #d3d0c6; padding-top: 6pt; font-size: 8pt; color: #6b6b63; }
    footer p { margin: 2pt 0; overflow-wrap: anywhere; }
  `;

  function exportReport(payload, options) {
    const opts = options || {};
    const html = renderHTML(payload);
    const open = opts.openWindow || window.open;
    const win = opts.targetWindow || open.call(window, "", "_blank", "width=900,height=1000");
    if (!win || !win.document) {
      throw new Error("The browser blocked the print view. Allow pop-ups for this site and try again.");
    }
    win.document.open();
    win.document.write(html);
    win.document.close();
    const trigger = () => {
      try {
        if (opts.printWindow) opts.printWindow(win);
        else win.focus(), win.print();
      } catch (error) {
        /* The user can still print manually from the opened view. */
      }
    };
    if (win.document.readyState === "complete") setTimeout(trigger, 60);
    else win.addEventListener("load", () => setTimeout(trigger, 60), { once: true });
    return win;
  }

  window.PatentLintPDF = { version: VERSION, renderHTML: renderHTML, exportReport: exportReport };
})();
