package parser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/SilenWang/patentlint-go/internal/docx"
	"github.com/SilenWang/patentlint-go/internal/patent"
	"github.com/SilenWang/patentlint-go/internal/pystr"
)

// CNIPA filing XML / ZIP loader, mirrors patentlint.parser.xml_loader.
//
// Namespace behaviour matches lxml's `find("tag")` as used by the oracle: only
// unprefixed (empty-namespace) elements match. Internal DTD entities are
// expanded with a hard amplification bound; external (SYSTEM/PUBLIC) entities
// are refused, so an XXE payload can never leave the process.

var xmlNotPatentSignals = []string{
	"description", "cn-claims", "claims", "cn-abstract", "abstract", "doc-page",
}

func inputErrorf(code string) error {
	msg, ok := docx.InputErrorMessages[code]
	if !ok {
		msg = "This file could not be analysed."
	}
	return &docx.InputError{Code: code, Message: msg}
}

type xmlNode struct {
	Local    string
	Space    string
	Attr     map[string]string
	Text     string
	Children []*xmlNode
	Tail     string
}

func (n *xmlNode) find(local string) *xmlNode {
	for _, c := range n.Children {
		if c.Space == "" && c.Local == local {
			return c
		}
	}
	return nil
}

func (n *xmlNode) findAll(local string) []*xmlNode {
	out := []*xmlNode{}
	for _, c := range n.Children {
		if c.Space == "" && c.Local == local {
			out = append(out, c)
		}
	}
	return out
}

// firstDescendant mirrors Element.find(".//tag"): a descendant, never self.
func (n *xmlNode) firstDescendant(local string) *xmlNode {
	for _, c := range n.Children {
		if c.Space == "" && c.Local == local {
			return c
		}
		if found := c.firstDescendant(local); found != nil {
			return found
		}
	}
	return nil
}

// iter mirrors Element.iter(tag): self and all descendants, document order.
func (n *xmlNode) iter(local string) []*xmlNode {
	out := []*xmlNode{}
	if n.Space == "" && n.Local == local {
		out = append(out, n)
	}
	for _, c := range n.Children {
		out = append(out, c.iter(local)...)
	}
	return out
}

func (n *xmlNode) get(name string) string { return n.Attr[name] }

// iterText mirrors _iter_text.
func iterText(n *xmlNode) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString(n.Text)
	for _, c := range n.Children {
		b.WriteString(iterText(c))
		b.WriteString(c.Tail)
	}
	return b.String()
}

const (
	maxEntityDepth  = 8
	maxEntityExpand = 1 << 20
)

var entityDeclRe = regexp.MustCompile(`<!ENTITY\s+([A-Za-z_][\w.\-]*)\s+(?:"([^"]*)"|'([^']*)')\s*>`)

// expandInternalEntities expands internal DTD entity declarations and refuses
// external ones. It returns the doctype-free body.
func expandInternalEntities(data []byte) ([]byte, error) {
	text := string(data)
	idx := strings.Index(text, "<!DOCTYPE")
	if idx < 0 {
		return data, nil
	}
	// Find the end of the doctype declaration, tracking one internal subset.
	end := -1
	inSubset := false
	for i := idx; i < len(text); i++ {
		switch text[i] {
		case '[':
			inSubset = true
		case ']':
			inSubset = false
		case '>':
			if !inSubset {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return nil, errors.New("unterminated doctype")
	}
	decl := text[idx : end+1]
	if strings.Contains(decl, "SYSTEM") || strings.Contains(decl, "PUBLIC") {
		return nil, errors.New("external entities are not allowed")
	}
	entities := map[string]string{}
	for _, m := range entityDeclRe.FindAllStringSubmatch(decl, -1) {
		value := m[2]
		if m[3] != "" {
			value = m[3]
		}
		entities[m[1]] = value
	}

	body := text[:idx] + text[end+1:]
	if len(entities) == 0 {
		return []byte(body), nil
	}

	var expand func(s string, depth int, budget *int) (string, error)
	expand = func(s string, depth int, budget *int) (string, error) {
		if depth > maxEntityDepth {
			return "", errors.New("entity nesting too deep")
		}
		var b strings.Builder
		for i := 0; i < len(s); {
			if s[i] != '&' {
				b.WriteByte(s[i])
				i++
				continue
			}
			semi := strings.IndexByte(s[i:], ';')
			if semi < 0 {
				return "", errors.New("unterminated entity reference")
			}
			name := s[i+1 : i+semi]
			if value, ok := entities[name]; ok {
				expanded, err := expand(value, depth+1, budget)
				if err != nil {
					return "", err
				}
				*budget -= len(expanded)
				if *budget < 0 {
					return "", errors.New("entity expansion exceeds limit")
				}
				b.WriteString(expanded)
			} else {
				switch name {
				case "amp", "lt", "gt", "quot", "apos":
					b.WriteString(s[i : i+semi+1])
				default:
					return "", errors.New("unknown entity " + name)
				}
			}
			i += semi + 1
		}
		return b.String(), nil
	}
	budget := maxEntityExpand
	out, err := expand(body, 0, &budget)
	if err != nil {
		return nil, err
	}
	return []byte(out), nil
}

func parseXMLTree(data []byte) (*xmlNode, error) {
	lim := docx.DefaultLimits()
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	nodes := 0
	root := &xmlNode{Local: "#document", Attr: map[string]string{}}
	stack := []*xmlNode{root}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			nodes++
			if nodes > lim.MaxXMLNodes {
				return nil, errors.New("excessive element count")
			}
			if len(stack) > lim.MaxXMLDepth {
				return nil, errors.New("excessive nesting depth")
			}
			n := &xmlNode{Local: t.Name.Local, Space: t.Name.Space, Attr: map[string]string{}}
			for _, a := range t.Attr {
				n.Attr[a.Name.Local] = a.Value
			}
			top := stack[len(stack)-1]
			top.Children = append(top.Children, n)
			stack = append(stack, n)
		case xml.CharData:
			top := stack[len(stack)-1]
			if len(top.Children) == 0 {
				top.Text += string(t)
			} else {
				top.Children[len(top.Children)-1].Tail += string(t)
			}
		case xml.EndElement:
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if len(root.Children) == 0 {
		return nil, errors.New("empty document")
	}
	return root.Children[0], nil
}

func looksLikePatentXML(root *xmlNode) bool {
	for _, sig := range xmlNotPatentSignals {
		if root.Space == "" && root.Local == sig {
			return true
		}
		if root.firstDescendant(sig) != nil {
			return true
		}
	}
	return false
}

func extractParagraphs(parent *xmlNode, sectionTag string) []string {
	if parent == nil {
		return []string{}
	}
	section := parent.find(sectionTag)
	if section == nil {
		return []string{}
	}
	out := []string{}
	for _, p := range section.findAll("p") {
		out = append(out, iterText(p))
	}
	return out
}

func extractParagraphNumbers(desc *xmlNode) []int {
	if desc == nil {
		return []int{}
	}
	nums := []int{}
	for _, p := range desc.iter("p") {
		if raw, ok := p.Attr["num"]; ok {
			if n, err := strconv.Atoi(raw); err == nil {
				nums = append(nums, n)
			}
		}
	}
	sortInts(nums)
	return nums
}

var (
	xmlDescTagToField = map[string]string{
		"technical-field":         "technical_field",
		"background-art":          "background",
		"disclosure":              "summary",
		"description-of-drawings": "drawings_description",
		"mode-for-invention":      "detailed_description",
	}
)

func parseClaimRefID(idref string) (int, bool) {
	if idref == "" {
		return 0, false
	}
	if idx := strings.LastIndex(idref, "."); idx >= 0 {
		idref = idref[idx+1:]
	}
	digits := ""
	for i := len(idref) - 1; i >= 0; i-- {
		if idref[i] >= '0' && idref[i] <= '9' {
			digits = string(idref[i]) + digits
			continue
		}
		break
	}
	if digits == "" {
		return 0, false
	}
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0, false
	}
	return n, true
}

func parseClaimsXML(claimsEl *xmlNode) []patent.Claim {
	if claimsEl == nil {
		return []patent.Claim{}
	}
	claims := []patent.Claim{}
	for _, claimEl := range claimsEl.findAll("claim") {
		numRaw := claimEl.get("num")
		if numRaw == "" {
			numRaw = "0"
		}
		num, err := strconv.Atoi(numRaw)
		if err != nil {
			continue
		}
		text := pystr.Strip(iterText(claimEl))
		deps := []int{}
		for _, ref := range claimEl.iter("claim-ref") {
			if depNum, ok := parseClaimRefID(ref.get("idref")); ok && depNum != num {
				deps = append(deps, depNum)
			}
		}
		deps = dedupeSorted(deps)
		claims = append(claims, patent.Claim{
			ID:                num,
			Text:              text,
			Independent:       len(deps) == 0,
			Dependencies:      deps,
			MultipleDependent: len(deps) > 1,
			MethodClaim:       false,
		})
	}
	return claims
}

func extractAbstractText(abstractEl *xmlNode) string {
	if abstractEl == nil {
		return ""
	}
	parts := []string{}
	for _, tag := range []string{"abst-problem", "abst-solution"} {
		if sub := abstractEl.find(tag); sub != nil {
			for _, p := range sub.findAll("p") {
				parts = append(parts, iterText(p))
			}
		}
	}
	for _, p := range abstractEl.findAll("p") {
		parts = append(parts, iterText(p))
	}
	return pystr.Strip(strings.Join(parts, "\n"))
}

func countFiguresXML(root *xmlNode) int {
	drawings := root.firstDescendant("cn-drawings")
	if drawings == nil {
		drawings = root.firstDescendant("drawings")
	}
	if drawings == nil {
		return 0
	}
	return len(drawings.findAll("figure"))
}

func extractFigureRefsXML(root *xmlNode) []string {
	out := []string{}
	for _, ref := range root.iter("figref") {
		if t := iterText(ref); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ParseCNIPAXML mirrors parse_cnipa_xml.
func ParseCNIPAXML(data []byte) (*CnPatentDocument, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, inputErrorf(docx.CodeEmptyFile)
	}
	body, err := expandInternalEntities(data)
	if err != nil {
		return nil, inputErrorf(docx.CodeXMLMalformed)
	}
	root, err := parseXMLTree(body)
	if err != nil {
		return nil, inputErrorf(docx.CodeXMLMalformed)
	}
	if !looksLikePatentXML(root) {
		return nil, inputErrorf(docx.CodeXMLNotPatent)
	}

	hasDocPages := root.firstDescendant("doc-page") != nil
	hasDescription := root.firstDescendant("description") != nil
	if hasDocPages && !hasDescription {
		return &CnPatentDocument{
			PatentType:         CnInvention,
			InputFormat:        "xml",
			HasDocPageFallback: true,
		}, nil
	}

	applType := ""
	if applRef := root.firstDescendant("application-reference"); applRef != nil {
		applType = applRef.get("appl-type")
	}
	patentType := CnInvention
	if strings.Contains(strings.ToLower(applType), "utility") {
		patentType = CnUtilityModel
	}

	desc := root.firstDescendant("description")
	title := ""
	if desc != nil {
		if titleEl := desc.find("invention-title"); titleEl != nil {
			title = pystr.Strip(iterText(titleEl))
		}
	}

	technicalField := extractParagraphs(desc, "technical-field")
	background := extractParagraphs(desc, "background-art")
	summary := extractParagraphs(desc, "disclosure")
	drawingsDescription := extractParagraphs(desc, "description-of-drawings")
	detailedDescription := extractParagraphs(desc, "mode-for-invention")

	sectionOrder := []string{}
	if desc != nil {
		for _, child := range desc.Children {
			if child.Space != "" {
				continue
			}
			if key, ok := xmlDescTagToField[child.Local]; ok {
				if !containsStringSlice(sectionOrder, key) {
					sectionOrder = append(sectionOrder, key)
				}
			}
		}
	}

	if applType == "" {
		bodyText := strings.Join(concatStrings(technicalField, background, summary, detailedDescription), " ")
		if strings.Count(bodyText, "本实用新型") > strings.Count(bodyText, "本发明") {
			patentType = CnUtilityModel
		}
	}

	paragraphNumbers := extractParagraphNumbers(desc)

	claimsEl := root.firstDescendant("cn-claims")
	if claimsEl == nil {
		claimsEl = root.firstDescendant("claims")
	}
	claims := parseClaimsXML(claimsEl)

	abstractEl := root.firstDescendant("cn-abstract")
	if abstractEl == nil {
		abstractEl = root.firstDescendant("abstract")
	}
	abstractText := extractAbstractText(abstractEl)

	figureCount := countFiguresXML(root)
	figureRefs := extractFigureRefsXML(root)

	abstractCharCount := len([]rune(strings.NewReplacer("\n", "", " ", "").Replace(abstractText)))

	return &CnPatentDocument{
		PatentType:              patentType,
		Title:                   title,
		TechnicalField:          technicalField,
		Background:              background,
		Summary:                 summary,
		DrawingsDescription:     drawingsDescription,
		DetailedDescription:     detailedDescription,
		Claims:                  claims,
		AbstractText:            abstractText,
		AbstractCharCount:       abstractCharCount,
		ParagraphNumbers:        paragraphNumbers,
		FigureCount:             figureCount,
		FigureRefs:              figureRefs,
		HasParagraphNumbering:   len(paragraphNumbers) > 0,
		InputFormat:             "xml",
		SectionOrder:            sectionOrder,
		SectionSourceStrategies: map[string]string{},
	}, nil
}

func concatStrings(parts ...[]string) []string {
	out := []string{}
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// ExtractCNXMLFromZIP mirrors extract_cn_xml_from_zip.
func ExtractCNXMLFromZIP(data []byte, limits docx.Limits) ([]byte, string, error) {
	lim := limits.Or()
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, "", inputErrorf(docx.CodeZipCorrupt)
	}
	if len(reader.File) > lim.MaxEntries {
		return nil, "", inputErrorf(docx.CodeZipLimit)
	}
	total := int64(0)
	for _, f := range reader.File {
		if !strings.HasSuffix(strings.ToLower(f.Name), ".xml") {
			continue
		}
		if f.UncompressedSize64 > uint64(lim.MaxPartBytes) {
			return nil, "", inputErrorf(docx.CodeZipLimit)
		}
		total += int64(f.UncompressedSize64)
		if total > int64(lim.MaxTotalBytes) {
			return nil, "", inputErrorf(docx.CodeZipLimit)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, "", inputErrorf(docx.CodeZipCorrupt)
		}
		xmlData, err := io.ReadAll(io.LimitReader(rc, int64(lim.MaxPartBytes)+1))
		rc.Close()
		if err != nil {
			return nil, "", inputErrorf(docx.CodeZipCorrupt)
		}
		if int64(len(xmlData)) > lim.MaxPartBytes {
			return nil, "", inputErrorf(docx.CodeZipLimit)
		}
		expanded, err := expandInternalEntities(xmlData)
		if err != nil {
			continue
		}
		root, err := parseXMLTree(expanded)
		if err != nil {
			continue
		}
		if root.Space == "" && (root.Local == "cn-application-body" || root.Local == "application-body") {
			return xmlData, f.Name, nil
		}
	}
	return nil, "", inputErrorf(docx.CodeZipNoXML)
}

func sortInts(xs []int) {
	for i := 1; i < len(xs); i++ {
		for j := i; j > 0 && xs[j] < xs[j-1]; j-- {
			xs[j], xs[j-1] = xs[j-1], xs[j]
		}
	}
}
