package learning

import (
	"bytes"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	ValueMarkersMatch      = "markers_match"
	ValueMarkersMissing    = "markers_missing"
	ValueMarkersAbsent     = "no_checkable_markers"
	ValueMarkersDisavowed  = "markers_disavowed"
	ValueMarkersUnverified = "markers_unverified"
)

var (
	isoDatePattern        = regexp.MustCompile(`\b([0-9]{4})-([0-9]{1,2})-([0-9]{1,2})\b`)
	isoMonthPattern       = regexp.MustCompile(`\b([0-9]{4})-([0-9]{1,2})\b`)
	numericDatePattern    = regexp.MustCompile(`\b([0-9]{1,2})/([0-9]{1,2})/([0-9]{4})\b`)
	monthDatePattern      = regexp.MustCompile(`(?i)\b(january|jan\.?|february|feb\.?|march|mar\.?|april|apr\.?|may|june|jun\.?|july|jul\.?|august|aug\.?|september|sept?\.?|october|oct\.?|november|nov\.?|december|dec\.?)\s+([0-9]{1,2})(?:st|nd|rd|th)?[,]?\s+([0-9]{4})\b`)
	dayMonthDatePattern   = regexp.MustCompile(`(?i)\b([0-9]{1,2})(?:st|nd|rd|th)?\s+(january|jan\.?|february|feb\.?|march|mar\.?|april|apr\.?|may|june|jun\.?|july|jul\.?|august|aug\.?|september|sept?\.?|october|oct\.?|november|nov\.?|december|dec\.?)[,]?\s+([0-9]{4})\b`)
	monthYearPattern      = regexp.MustCompile(`(?i)\b(january|jan\.?|february|feb\.?|march|mar\.?|april|apr\.?|may|june|jun\.?|july|jul\.?|august|aug\.?|september|sept?\.?|october|oct\.?|november|nov\.?|december|dec\.?)\s+([0-9]{4})\b`)
	monthOnlyPattern      = regexp.MustCompile(`(?i)\b(january|jan\.?|february|feb\.?|march|mar\.?|april|apr\.?|may|june|jun\.?|july|jul\.?|august|aug\.?|september|sept?\.?|october|oct\.?|november|nov\.?|december|dec\.?)\b`)
	criticalNumberPattern = regexp.MustCompile(`-?(?:[0-9]{1,3}(?:,[0-9]{3})+|[0-9]+)(?:\.[0-9]+)?`)
	numberWordPattern     = regexp.MustCompile(`(?i)\b(?:zero|one|two|three|four|five|six|seven|eight|nine|ten|eleven|twelve|thirteen|fourteen|fifteen|sixteen|seventeen|eighteen|nineteen|twenty|thirty|forty|fifty|sixty|seventy|eighty|ninety|hundred|thousand|million|billion|first|second|third|fourth|fifth|sixth|seventh|eighth|ninth|tenth|eleventh|twelfth|thirteenth|fourteenth|fifteenth|sixteenth|seventeenth|eighteenth|nineteenth|twentieth|thirtieth|fortieth|fiftieth|sixtieth|seventieth|eightieth|ninetieth)\b`)
	currencyCodePattern   = regexp.MustCompile(`(?i)\b(?:USD|CAD|EUR|GBP|JPY|AUD|NZD|CHF|CNY|INR|MXN|BRL|SEK|NOK|DKK|PLN|KRW|SGD|HKD|ZAR|TRY|ILS|THB|IDR|MYR|PHP|CZK|HUF|RON|BGN|ISK)\b`)
	currencySymbolPattern = regexp.MustCompile(`[$€£¥₹₩₽]`)
	currencyWordPattern   = regexp.MustCompile(`(?i)\b(?:dollars?|euros?|pounds?|sterling|yen|yuan|renminbi|rupees?|francs?|pesos?|won|baht|kronor|kroner|krona|zlotys?|forints?|lira|shekels?|dirhams?|rubles?|real|reais)\b`)
	percentPattern        = regexp.MustCompile(`(?i)%|\bpercent(?:age)?\b`)
	periodUnitPattern     = regexp.MustCompile(`(?i)\bbusiness[ -]+days?\b|\b(?:hours?|hrs?|hourly|days?|daily|weeks?|weekly|months?|monthly|years?|annually|annual|yearly|net)\b`)
	disavowalCuePattern   = regexp.MustCompile(`(?i)\b(?:not|never|withdrawn|superseded|retracted|rescinded|canceled|cancelled|revoked|rejected|unaccepted|unapproved|unagreed|invalid|obsolete|earlier|previous|prior|old|former)\b|\bno\s+(?:longer|rate|price|offer|term)\b`)
)

var recurringDateStartPattern = regexp.MustCompile(`(?i)\b(?:each|every)\s+(january|jan\.?|february|feb\.?|march|mar\.?|april|apr\.?|may|june|jun\.?|july|jul\.?|august|aug\.?|september|sept?\.?|october|oct\.?|november|nov\.?|december|dec\.?)\s+([0-9]{1,2})(?:st|nd|rd|th)?[,]?\s+(?:beginning|starting|commencing)\s+in\s+([0-9]{4})\b`)

// CheckProposalValueMarkers compares literal operation-sensitive markers in a
// model value with markers in its exact source quote. A match is only lexical
// consistency; it does not establish entailment, units, meaning, or negation.
func CheckProposalValueMarkers(value, quote string) string {
	proposed := proposalValueMarkers(value)
	if len(proposed) == 0 {
		return ValueMarkersAbsent
	}
	quoted := proposalValueMarkers(quote)
	for marker, count := range proposed {
		if quoted[marker] < count {
			return ValueMarkersMissing
		}
	}
	return ValueMarkersMatch
}

// CheckProposalValueMarkersInSource repeats the marker check and scans a small
// same-sentence window around the exact source span for explicit negation,
// withdrawal, or prior-value cues. These cues are conservative warnings, not
// semantic proof.
func CheckProposalValueMarkersInSource(value, quote string, source []byte, startByte, endByte int) string {
	status := CheckProposalValueMarkers(value, quote)
	if startByte < 0 || endByte <= startByte || endByte > len(source) || !bytes.Equal(source[startByte:endByte], []byte(quote)) {
		return ValueMarkersUnverified
	}
	windowStart := startByte - 48
	if windowStart < 0 {
		windowStart = 0
	}
	windowEnd := endByte + 48
	if windowEnd > len(source) {
		windowEnd = len(source)
	}
	for index := startByte - 1; index >= windowStart; index-- {
		if isSourceSentenceBoundary(source[index]) {
			windowStart = index + 1
			break
		}
	}
	if isSourceSentenceBoundary(source[endByte-1]) {
		// The exact quote may include its terminating punctuation. Treat that
		// boundary as the end of its sentence instead of scanning into the next
		// sentence for unrelated disavowal cues.
		windowEnd = endByte
	} else {
		for index := endByte; index < windowEnd; index++ {
			if isSourceSentenceBoundary(source[index]) {
				windowEnd = index
				break
			}
		}
	}
	if disavowalCuePattern.Match(source[windowStart:windowEnd]) {
		return ValueMarkersDisavowed
	}
	return status
}

func isSourceSentenceBoundary(value byte) bool {
	switch value {
	case '.', '!', '?', '\n', '\r':
		return true
	default:
		return false
	}
}

func proposalValueMarkers(text string) map[string]int {
	markers := make(map[string]int)
	remaining := text
	// A recurring month/day paired with an explicit starting year expresses
	// that first effective date even when the source does not format it as one
	// contiguous calendar date (for example, "each January 1 beginning in
	// 2028"). Keep this recognition narrow so unrelated dates in a quote do
	// not get combined into a proposed date.
	remaining = consumeDatePattern(remaining, recurringDateStartPattern, func(groups []string) []string {
		return fullDateMarkers(groups[3], monthNumber(groups[1]), groups[2])
	}, markers)
	remaining = consumeDatePattern(remaining, isoDatePattern, func(groups []string) []string {
		return fullDateMarkers(groups[1], groups[2], groups[3])
	}, markers)
	remaining = consumeDatePattern(remaining, numericDatePattern, func(groups []string) []string {
		return fullDateMarkers(groups[3], groups[1], groups[2])
	}, markers)
	remaining = consumeDatePattern(remaining, monthDatePattern, func(groups []string) []string {
		return fullDateMarkers(groups[3], monthNumber(groups[1]), groups[2])
	}, markers)
	remaining = consumeDatePattern(remaining, dayMonthDatePattern, func(groups []string) []string {
		return fullDateMarkers(groups[3], monthNumber(groups[2]), groups[1])
	}, markers)
	remaining = consumeDatePattern(remaining, isoMonthPattern, func(groups []string) []string {
		return partialDateMarkers(groups[1], groups[2])
	}, markers)
	remaining = consumeDatePattern(remaining, monthYearPattern, func(groups []string) []string {
		return partialDateMarkers(groups[2], monthNumber(groups[1]))
	}, markers)
	remaining = consumeDatePattern(remaining, monthOnlyPattern, func(groups []string) []string {
		return []string{"month:" + monthNumber(groups[1])}
	}, markers)

	for _, match := range criticalNumberPattern.FindAllString(remaining, -1) {
		markers["number:"+normalizeNumber(match)]++
	}
	for _, match := range numberWordPattern.FindAllString(remaining, -1) {
		markers["number-word:"+strings.ToLower(match)]++
	}
	for _, match := range currencyCodePattern.FindAllString(remaining, -1) {
		markers["currency:"+strings.ToUpper(match)]++
	}
	for _, match := range currencySymbolPattern.FindAllString(remaining, -1) {
		markers["currency-symbol:"+match]++
	}
	for _, match := range currencyWordPattern.FindAllString(remaining, -1) {
		markers["currency-word:"+normalizeCurrencyWord(match)]++
	}
	for range percentPattern.FindAllString(remaining, -1) {
		markers["unit:percent"]++
	}
	for _, match := range periodUnitPattern.FindAllString(remaining, -1) {
		markers[normalizePeriodUnit(match)]++
	}
	return markers
}

func normalizeCurrencyWord(value string) string {
	word := strings.ToLower(value)
	switch word {
	case "dollars", "dollar":
		return "dollar"
	case "euros", "euro":
		return "euro"
	case "pounds", "pound", "sterling":
		return "pound"
	case "yen":
		return "yen"
	case "yuan", "renminbi":
		return "yuan"
	case "rupees", "rupee":
		return "rupee"
	case "francs", "franc":
		return "franc"
	case "pesos", "peso":
		return "peso"
	case "won":
		return "won"
	case "baht":
		return "baht"
	case "kronor", "kroner", "krona":
		return "krona"
	case "zlotys", "zloty":
		return "zloty"
	case "forints", "forint":
		return "forint"
	case "lira":
		return "lira"
	case "shekels", "shekel":
		return "shekel"
	case "dirhams", "dirham":
		return "dirham"
	case "rubles", "ruble":
		return "ruble"
	case "reais", "real":
		return "real"
	default:
		return word
	}
}

func consumeDatePattern(text string, pattern *regexp.Regexp, makeMarkers func([]string) []string, markers map[string]int) string {
	indices := pattern.FindAllStringSubmatchIndex(text, -1)
	if len(indices) == 0 {
		return text
	}
	var result strings.Builder
	last := 0
	for _, indicesForMatch := range indices {
		groups := make([]string, len(indicesForMatch)/2)
		for group := range groups {
			start, end := indicesForMatch[group*2], indicesForMatch[group*2+1]
			if start >= 0 && end >= start {
				groups[group] = text[start:end]
			}
		}
		dateMarkers := makeMarkers(groups)
		if !validDateMarkers(dateMarkers) {
			continue
		}
		start, end := indicesForMatch[0], indicesForMatch[1]
		if start < last {
			continue
		}
		result.WriteString(text[last:start])
		result.WriteString(strings.Repeat(" ", end-start))
		last = end
		for _, marker := range dateMarkers {
			markers[marker]++
		}
	}
	if last == 0 {
		return text
	}
	result.WriteString(text[last:])
	return result.String()
}

func fullDateMarkers(yearValue, monthValue, dayValue string) []string {
	month := monthNumber(monthValue)
	if month == "" {
		return nil
	}
	date, err := parseDateParts(yearValue, month, dayValue)
	if err != nil {
		return nil
	}
	return []string{
		"date:" + date,
		"year:" + date[:4],
		"month:" + date[5:7],
		"day:" + date[8:10],
	}
}

func partialDateMarkers(yearValue, monthValue string) []string {
	month := monthNumber(monthValue)
	if month == "" {
		return nil
	}
	date, err := parseDateParts(yearValue, month, "1")
	if err != nil {
		return nil
	}
	return []string{"month-year:" + date[:7], "year:" + date[:4], "month:" + date[5:7]}
}

func validDateMarkers(markers []string) bool {
	return len(markers) > 0
}

func parseDateParts(yearValue, monthValue, dayValue string) (string, error) {
	year, yearErr := strconv.Atoi(yearValue)
	month, monthErr := strconv.Atoi(monthValue)
	day, dayErr := strconv.Atoi(dayValue)
	if yearErr != nil || monthErr != nil || dayErr != nil || year < 1 || month < 1 || month > 12 || day < 1 || day > 31 {
		return "", errors.New("invalid date value")
	}
	date := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if date.Year() != year || int(date.Month()) != month || date.Day() != day {
		return "", errors.New("invalid date value")
	}
	return date.Format("2006-01-02"), nil
}

func normalizeNumber(value string) string {
	number := strings.ReplaceAll(value, ",", "")
	parsed, ok := new(big.Rat).SetString(number)
	if !ok {
		return number
	}
	return parsed.RatString()
}

func monthNumber(value string) string {
	value = strings.TrimSuffix(value, ".")
	if numericMonth, err := strconv.Atoi(value); err == nil && numericMonth >= 1 && numericMonth <= 12 {
		if numericMonth < 10 {
			return "0" + strconv.Itoa(numericMonth)
		}
		return strconv.Itoa(numericMonth)
	}
	month := strings.ToLower(strings.TrimSuffix(value, "ary"))
	month = strings.TrimSpace(month)
	if len(month) > 3 {
		month = month[:3]
	}
	months := map[string]string{
		"jan": "01", "feb": "02", "mar": "03", "apr": "04", "may": "05", "jun": "06",
		"jul": "07", "aug": "08", "sep": "09", "oct": "10", "nov": "11", "dec": "12",
	}
	if number, ok := months[month]; ok {
		return number
	}
	return ""
}

func normalizePeriodUnit(value string) string {
	unit := strings.ToLower(strings.Join(strings.Fields(strings.ReplaceAll(value, "-", " ")), " "))
	switch unit {
	case "hour", "hours", "hr", "hrs", "hourly":
		return "period:hour"
	case "day", "days", "daily":
		return "period:day"
	case "week", "weeks", "weekly":
		return "period:week"
	case "month", "months", "monthly":
		return "period:month"
	case "year", "years", "annual", "annually", "yearly":
		return "period:year"
	case "business day", "business days":
		return "period:business-day"
	case "net":
		return "term:net"
	default:
		return "period:" + unit
	}
}
