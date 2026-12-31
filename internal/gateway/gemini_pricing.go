package gateway

import (
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

const geminiPricingURL = "https://aistudio.google.com/docs/pricing.md"

var geminiPriceModel = regexp.MustCompile("\\[`(gemini-[a-z0-9.-]+)`\\]\\(/docs/models/")
var geminiPriceTable = regexp.MustCompile(`(?is)<table\b[^>]*>.*?</table>|\{% table %\}.*?\{% /table %\}`)
var geminiTier = regexp.MustCompile(`(?im)^\s*(Standard|Batch|Flex|Priority|Contributor|Scale Tier|Provisioned Throughput)\s*$|\{% tab title="([^"]+)" %\}`)
var geminiDatedRate = regexp.MustCompile(`^\s*(\$[0-9.]+) through ([A-Za-z]+ [0-9]+, [0-9]{4})\.\s*(\$[0-9.]+) starting ([A-Za-z]+ [0-9]+, [0-9]{4})\.\s*$`)
var geminiContextRate = regexp.MustCompile(`(?i)^(\$[0-9.]+), prompts (?:<=|≤) ([0-9]+)([km]?) tokens\s+(\$[0-9.]+), prompts > ([0-9]+)([km]?)(?: tokens)?$`)

func geminiRateText(value string) (string, bool) {
	var rates []string
	for line := range strings.SplitSeq(value, "\n") {
		line = strings.TrimRight(strings.TrimSpace(line), " \\")
		if line == "" || strings.Contains(line, "(storage price)") || strings.HasPrefix(line, "Equivalent to ") {
			continue
		}
		rates = append(rates, line)
	}
	// Use the published text rate when Google lists separate modalities.
	if len(rates) > 1 && (strings.HasSuffix(rates[0], " (text)") || strings.HasSuffix(rates[0], " (text / image / video)")) {
		return rates[0], true
	}
	return strings.Join(rates, "\n"), false
}

func parseGeminiRate(value string, now time.Time) (*string, bool) {
	value = strings.NewReplacer(" (text / image / video / audio)", "", " (text / image / video)", "", " (text)", "", " (audio)", "").Replace(value)
	if parts := geminiDatedRate.FindStringSubmatch(value); parts != nil {
		last, lastErr := time.Parse("January 2, 2006", parts[2])
		first, firstErr := time.Parse("January 2, 2006", parts[4])
		if lastErr != nil || firstErr != nil || !last.AddDate(0, 0, 1).Equal(first) {
			return nil, false
		}
		if now.UTC().Before(first) {
			return parsePrice(parts[1])
		}
		return parsePrice(parts[3])
	}
	return parsePrice(value)
}

// The Markdown source contains HTML tables, with both <th> and <td> data
// cells. Keep line breaks: a cell may contain multiple dates or a storage fee.
func geminiTableRows(table string) [][]string {
	var rows [][]string
	if strings.HasPrefix(table, "{% table %}") {
		// Older versions used Markdoc tables.
		for _, row := range strings.Split(strings.TrimSuffix(table, "{% /table %}"), "\n  ---") {
			cells := strings.Split(row, "\n  * ")
			if len(cells) == 4 {
				rows = append(rows, []string{strings.TrimSpace(cells[1]), strings.TrimSpace(cells[2]), strings.TrimSpace(cells[3])})
			}
		}
		return rows
	}
	doc, err := html.Parse(strings.NewReader(table))
	if err != nil {
		return nil
	}
	for tr := range doc.Descendants() {
		if tr.DataAtom != atom.Tr {
			continue
		}
		var row []string
		for cell := range tr.ChildNodes() {
			if cell.DataAtom != atom.Td && cell.DataAtom != atom.Th {
				continue
			}
			var text strings.Builder
			for n := range cell.Descendants() {
				if n.Type == html.TextNode {
					text.WriteString(n.Data)
				} else if n.DataAtom == atom.Br {
					text.WriteByte('\n')
				}
			}
			row = append(row, strings.TrimSpace(text.String()))
		}
		rows = append(rows, row)
	}
	return rows
}

func geminiStandardRows(section string, tables [][]int) [][]string {
	start := 0
	for _, bounds := range tables {
		intro := section[start:bounds[0]]
		start = bounds[1]
		tiers := geminiTier.FindAllStringSubmatch(intro, -1)
		if len(tiers) == 0 {
			// Some models have a single, untabbed paid tier.
			if len(tables) != 1 {
				continue
			}
		} else if last := tiers[len(tiers)-1]; !strings.EqualFold(last[1]+last[2], "Standard") {
			continue
		}
		rows := geminiTableRows(section[bounds[0]:bounds[1]])
		if len(rows) > 0 && len(rows[0]) == 3 && rows[0][0] == "Feature" && rows[0][1] == "Free Tier" &&
			strings.Join(strings.Fields(rows[0][2]), " ") == "Paid Tier, per 1M tokens in USD" {
			return rows[1:]
		}
	}
	return nil
}

func parseGeminiPricing(markdown string, now time.Time) ([]modelPrice, error) {
	prices := []modelPrice{}
	seen := map[string]bool{}
	markdown = strings.ReplaceAll(markdown, "\r\n", "\n")
	for _, section := range strings.Split("\n"+markdown, "\n## ")[1:] {
		tables := geminiPriceTable.FindAllStringIndex(section, -1)
		if len(tables) == 0 {
			continue
		}
		intro := section[:tables[0][0]]
		firstModel := geminiPriceModel.FindStringIndex(intro)
		if firstModel == nil {
			continue
		}
		modelList, _, _ := strings.Cut(intro[firstModel[0]:], "\n\n")
		model := geminiPriceModel.FindAllStringSubmatch(modelList, -1)
		price := modelPrice{LongPolicy: "none", OutputApplicable: model[0][1] != "gemini-embedding-001"}
		// Keep the original token cells and whether the extracted prices are
		// safe to use when a request's modality breakdown isn't available.
		source := map[string]any{"text_only": false}
		valid := true
		for _, cells := range geminiStandardRows(section, tables) {
			if len(cells) != 3 {
				continue
			}
			label, paid := cells[0], cells[2]
			var target, longTarget **string
			switch label {
			case "Input price", "Input price (text, image, video)":
				target, longTarget = &price.Input, &price.LongInput
			case "Output price", "Output price (including thinking tokens)":
				target, longTarget = &price.Output, &price.LongOutput
			case "Context caching price":
				target, longTarget = &price.Cached, &price.LongCached
			default:
				continue
			}
			if paid == "Not available" || paid == "Not applicable" {
				continue
			}
			source[label] = paid
			value, textOnly := geminiRateText(strings.TrimSuffix(paid, "Implicit caching only (explicit caching is not supported)."))
			if textOnly {
				source["text_only"] = true
			}
			if *target != nil {
				return nil, errors.New("pricing_conflict")
			}
			if pair := geminiContextRate.FindStringSubmatch(value); pair != nil {
				short, long := tokenThreshold(pair[1:4]), tokenThreshold(pair[4:7])
				longRate, ok := parsePrice(pair[4])
				if short == nil || long == nil || *short != *long || !ok || (price.Threshold != nil && *price.Threshold != *short) {
					valid = false
					break
				}
				price.LongPolicy, price.Threshold = "tiered", short
				*longTarget, value = longRate, pair[1]
			}
			rate, ok := parseGeminiRate(value, now)
			if !ok {
				valid = false
				break
			}
			*target = rate
		}
		if !valid || price.Input == nil || (price.OutputApplicable && price.Output == nil) {
			continue
		}
		if price.Threshold != nil && (price.LongInput == nil || price.LongOutput == nil || (price.Cached != nil && price.LongCached == nil)) {
			continue
		}
		price.SourcePrices, _ = json.Marshal([]map[string]any{source})
		for _, match := range model {
			price.Model = match[1]
			if seen[price.Model] {
				return nil, errors.New("pricing_conflict")
			}
			seen[price.Model] = true
			prices = append(prices, price)
		}
	}
	if len(prices) == 0 {
		return nil, errors.New("pricing_format_changed")
	}
	// Google's /docs/models/gemini-4-helium redirects to /docs/models/gemini-helium.
	// Only mirror this exact ID while the source has no dedicated legacy entry.
	if seen["gemini-helium"] && !strings.Contains(markdown, "`gemini-4-helium`") {
		for _, p := range prices {
			if p.Model == "gemini-helium" {
				p.Model = "gemini-4-helium"
				prices = append(prices, p)
				break
			}
		}
	}
	return prices, nil
}
