// Package identity describes each country's national ID number (its format,
// check digit and issuing authority) and verifies numbers against the
// authority's register through a configured service.
package identity

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Scheme is one country's national ID number.
type Scheme struct {
	Country   string // ISO 3166-1 alpha-2
	Code      string // short name, e.g. NIN
	Label     string // full name, e.g. National Identification Number
	Authority string // who issues and verifies it, e.g. NIMC
	Example   string // what a number looks like (format only, not a real one)
	// MaxLength is how many characters the input accepts, separators
	// included; Numeric means digits only (the phone shows a number pad).
	MaxLength int
	Numeric   bool

	pattern *regexp.Regexp
	keep    string // characters kept when normalising: "digits", "alnum"
	check   func(string) bool
	format  func(string) string
}

// Normalize removes spaces, dashes and other separators, upper-cases
// letters, then writes the number in its usual form.
func (s *Scheme) Normalize(v string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(v) {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z' && s.keep == "alnum":
			b.WriteRune(r)
		}
	}
	out := b.String()
	if s.format != nil {
		out = s.format(out)
	}
	return out
}

// Validate normalises a number and checks its format and check digit.
func (s *Scheme) Validate(v string) (string, error) {
	n := s.Normalize(v)
	if n == "" {
		return "", fmt.Errorf("enter your %s", s.Code)
	}
	if !s.pattern.MatchString(n) {
		return "", fmt.Errorf("that is not a valid %s (it looks like %s)", s.Code, s.Example)
	}
	if s.check != nil && !s.check(n) {
		return "", fmt.Errorf("that %s does not add up: check it for a mistyped digit", s.Code)
	}
	return n, nil
}

// Pattern is the regular expression a normalised number matches, for apps
// that check as the user types.
func (s *Scheme) Pattern() string { return s.pattern.String() }

func digitsOnly(n int) *regexp.Regexp { return regexp.MustCompile(fmt.Sprintf(`^\d{%d}$`, n)) }

// builtin holds the schemes whose format is published. A country not here
// gets none unless NSP_ID_PATTERN describes its number (see For).
var builtin = map[string]Scheme{
	"NG": {Code: "NIN", Label: "National Identification Number", Authority: "National Identity Management Commission (NIMC)",
		Example: "11 digits", MaxLength: 11, Numeric: true, pattern: digitsOnly(11), keep: "digits"},
	"GH": {Code: "Ghana Card PIN", Label: "Ghana Card Personal Identification Number", Authority: "National Identification Authority (NIA)",
		Example: "GHA-123456789-1", MaxLength: 15,
		pattern: regexp.MustCompile(`^[A-Z]{3}-\d{8,9}-\d$`), keep: "alnum", format: ghanaCard},
	"KE": {Code: "ID number", Label: "National ID number (Maisha Namba)", Authority: "National Registration Bureau",
		Example: "8 or 9 digits", MaxLength: 9, Numeric: true, pattern: regexp.MustCompile(`^\d{6,9}$`), keep: "digits"},
	"UG": {Code: "NIN", Label: "National Identification Number", Authority: "National Identification and Registration Authority (NIRA)",
		Example: "CM12345678ABCD", MaxLength: 14, pattern: regexp.MustCompile(`^[A-Z][MF][0-9A-Z]{12}$`), keep: "alnum"},
	"TZ": {Code: "NIDA number", Label: "National Identification Number", Authority: "National Identification Authority (NIDA)",
		Example: "20 digits", MaxLength: 23, Numeric: true, pattern: digitsOnly(20), keep: "digits"},
	"RW": {Code: "ID number", Label: "National ID number", Authority: "National Identification Agency (NIDA)",
		Example: "16 digits", MaxLength: 16, Numeric: true, pattern: digitsOnly(16), keep: "digits"},
	"ZA": {Code: "ID number", Label: "South African identity number", Authority: "Department of Home Affairs",
		Example: "13 digits starting with the date of birth", MaxLength: 13, Numeric: true,
		pattern: digitsOnly(13), keep: "digits", check: southAfrica},
	"EG": {Code: "National ID", Label: "National ID number", Authority: "Civil Status Organization",
		Example: "14 digits", MaxLength: 14, Numeric: true, pattern: regexp.MustCompile(`^[23]\d{13}$`), keep: "digits", check: egypt},
	"IN": {Code: "Aadhaar", Label: "Aadhaar number", Authority: "Unique Identification Authority of India (UIDAI)",
		Example: "12 digits", MaxLength: 14, Numeric: true, pattern: regexp.MustCompile(`^[2-9]\d{11}$`), keep: "digits", check: verhoeff},
	"PK": {Code: "CNIC", Label: "Computerised National Identity Card number", Authority: "National Database and Registration Authority (NADRA)",
		Example: "12345-1234567-1", MaxLength: 15, Numeric: true,
		pattern: regexp.MustCompile(`^\d{5}-\d{7}-\d$`), keep: "digits", format: cnic},
	"BD": {Code: "NID", Label: "National ID number", Authority: "Bangladesh Election Commission",
		Example: "10, 13 or 17 digits", MaxLength: 17, Numeric: true,
		pattern: regexp.MustCompile(`^(\d{10}|\d{13}|\d{17})$`), keep: "digits"},
	"ID": {Code: "NIK", Label: "Nomor Induk Kependudukan", Authority: "Directorate General of Population and Civil Registration (Dukcapil)",
		Example: "16 digits", MaxLength: 16, Numeric: true, pattern: digitsOnly(16), keep: "digits", check: indonesia},
	"BR": {Code: "CPF", Label: "Cadastro de Pessoas Físicas", Authority: "Receita Federal",
		Example: "123.456.789-09", MaxLength: 14, Numeric: true, pattern: digitsOnly(11), keep: "digits", check: cpf},
}

// For is the national ID scheme this deployment uses, or nil for none.
// NSP_ID_CHECK=off turns it off. A country without a built-in scheme, or
// one whose scheme should differ, sets NSP_ID_PATTERN (a regular
// expression the normalised number must match) with NSP_ID_CODE,
// NSP_ID_LABEL, NSP_ID_AUTHORITY, NSP_ID_EXAMPLE and NSP_ID_CHARS
// (digits or alnum); NSP_ID_CHECKSUM adds luhn or verhoeff.
func For(iso2 string) *Scheme {
	if strings.EqualFold(os.Getenv("NSP_ID_CHECK"), "off") {
		return nil
	}
	iso2 = strings.ToUpper(iso2)
	s, ok := builtin[iso2]
	if p := os.Getenv("NSP_ID_PATTERN"); p != "" {
		re, err := regexp.Compile(p)
		if err != nil {
			return nil
		}
		s = Scheme{Code: "ID number", Label: "National ID number", Example: "as printed on your card",
			MaxLength: 32, pattern: re, keep: "alnum"}
		if strings.EqualFold(os.Getenv("NSP_ID_CHARS"), "digits") {
			s.keep, s.Numeric = "digits", true
		}
		switch strings.ToLower(os.Getenv("NSP_ID_CHECKSUM")) {
		case "luhn":
			s.check = luhn
		case "verhoeff":
			s.check = verhoeff
		}
		ok = true
	}
	if !ok {
		return nil
	}
	s.Country = iso2
	override := func(dst *string, key string) {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			*dst = v
		}
	}
	override(&s.Code, "NSP_ID_CODE")
	override(&s.Label, "NSP_ID_LABEL")
	override(&s.Authority, "NSP_ID_AUTHORITY")
	override(&s.Example, "NSP_ID_EXAMPLE")
	return &s
}

// Countries lists the countries with a built-in scheme.
func Countries() []string {
	out := make([]string, 0, len(builtin))
	for k := range builtin {
		out = append(out, k)
	}
	return out
}

// --- formats ---------------------------------------------------------------

func ghanaCard(n string) string {
	// GHA123456789 1 → GHA-123456789-1 (a country code, 8 or 9 digits, a check digit)
	if len(n) < 11 || len(n) > 13 {
		return n
	}
	for _, r := range n[:3] {
		if r < 'A' || r > 'Z' {
			return n
		}
	}
	return n[:3] + "-" + n[3:len(n)-1] + "-" + n[len(n)-1:]
}

func cnic(n string) string {
	if len(n) != 13 {
		return n
	}
	return n[:5] + "-" + n[5:12] + "-" + n[12:]
}

// --- check digits ----------------------------------------------------------

func luhn(n string) bool {
	sum, double := 0, false
	for i := len(n) - 1; i >= 0; i-- {
		d := int(n[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if double {
			if d *= 2; d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

var verhoeffD = [10][10]int{
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, {1, 2, 3, 4, 0, 6, 7, 8, 9, 5}, {2, 3, 4, 0, 1, 7, 8, 9, 5, 6},
	{3, 4, 0, 1, 2, 8, 9, 5, 6, 7}, {4, 0, 1, 2, 3, 9, 5, 6, 7, 8}, {5, 9, 8, 7, 6, 0, 4, 3, 2, 1},
	{6, 5, 9, 8, 7, 1, 0, 4, 3, 2}, {7, 6, 5, 9, 8, 2, 1, 0, 4, 3}, {8, 7, 6, 5, 9, 3, 2, 1, 0, 4},
	{9, 8, 7, 6, 5, 4, 3, 2, 1, 0},
}
var verhoeffP = [8][10]int{
	{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, {1, 5, 7, 6, 2, 8, 3, 0, 9, 4}, {5, 8, 0, 3, 7, 9, 6, 1, 4, 2},
	{8, 9, 1, 6, 0, 4, 3, 5, 2, 7}, {9, 4, 5, 3, 1, 2, 6, 8, 7, 0}, {4, 2, 8, 6, 5, 7, 3, 9, 0, 1},
	{2, 7, 9, 3, 8, 0, 6, 4, 1, 5}, {7, 0, 4, 6, 9, 1, 3, 2, 5, 8},
}

func verhoeff(n string) bool {
	c := 0
	for i := 0; i < len(n); i++ {
		d := int(n[len(n)-1-i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		c = verhoeffD[c][verhoeffP[i%8][d]]
	}
	return c == 0
}

func cpf(n string) bool {
	if len(n) != 11 || strings.Count(n, n[:1]) == 11 {
		return false // all-same numbers pass the arithmetic but are never issued
	}
	digit := func(upto int) int {
		sum := 0
		for i := 0; i < upto; i++ {
			sum += int(n[i]-'0') * (upto + 1 - i)
		}
		if r := sum * 10 % 11; r != 10 {
			return r
		}
		return 0
	}
	return digit(9) == int(n[9]-'0') && digit(10) == int(n[10]-'0')
}

func validDate(y, m, d int) bool {
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t.Year() == y && int(t.Month()) == m && t.Day() == d && !t.After(time.Now())
}

func atoi(s string) int { v, _ := strconv.Atoi(s); return v }

// South Africa: YYMMDD SSSS C A Z, the last a Luhn check digit.
func southAfrica(n string) bool {
	yy, mm, dd := atoi(n[0:2]), atoi(n[2:4]), atoi(n[4:6])
	if !validDate(1900+yy, mm, dd) && !validDate(2000+yy, mm, dd) {
		return false
	}
	if n[10] != '0' && n[10] != '1' {
		return false // citizen or permanent resident
	}
	return luhn(n)
}

// Egypt: century (2 = 1900s, 3 = 2000s), YYMMDD, then the governorate and
// a serial number.
func egypt(n string) bool {
	century := 1900
	if n[0] == '3' {
		century = 2000
	}
	return validDate(century+atoi(n[1:3]), atoi(n[3:5]), atoi(n[5:7]))
}

// Indonesia: province, regency and district (6 digits), then DDMMYY with
// 40 added to the day for women, then a serial number.
func indonesia(n string) bool {
	dd, mm, yy := atoi(n[6:8]), atoi(n[8:10]), atoi(n[10:12])
	if dd > 40 {
		dd -= 40
	}
	return validDate(1900+yy, mm, dd) || validDate(2000+yy, mm, dd)
}
