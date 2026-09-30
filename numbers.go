package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"text/scanner"

	restish "github.com/rest-sh/restish/v2"
)

const maxSafeNumber = 1<<53 - 1

func numberPrecisionError() error {
	return fmt.Errorf("shorthand predicates require response numbers and numeric literals within ±(2^53-1); use jq (--rsh-filter-lang jq) for larger values")
}

type filterOptions struct{ expression, language string }

var (
	shorthandIndexes = regexp.MustCompile(`\[-?[0-9]*(?::-?[0-9]*)?\]`)
	jqField          = regexp.MustCompile(`^\.[\pL_]`)
)

// Restish always selects jq for explicit jq mode and auto filters starting with
// .field. Guard other bracket expressions conservatively, except plain indexes,
// slices and flattening. Shorthand's evaluator compares numbers as float64.
func (f filterOptions) guardNumbers() (bool, error) {
	expr := strings.TrimSpace(f.expression)
	if strings.EqualFold(f.language, "jq") ||
		(!strings.EqualFold(f.language, "shorthand") && jqField.MatchString(expr)) ||
		!strings.Contains(shorthandIndexes.ReplaceAllString(expr, ""), "[") {
		return false, nil
	}
	var tokens scanner.Scanner
	tokens.Init(strings.NewReader(expr))
	// Leave filter syntax to Restish and inspect only unquoted numeric tokens.
	tokens.Error = func(*scanner.Scanner, string) {}
	for token := tokens.Scan(); token != scanner.EOF; token = tokens.Scan() {
		if token == scanner.Int || token == scanner.Float {
			n, err := strconv.ParseFloat(strings.ReplaceAll(tokens.TokenText(), "_", ""), 64)
			if err != nil || math.Abs(n) > maxSafeNumber {
				return false, numberPrecisionError()
			}
		}
	}
	return true, nil
}

func jsonContentType(guardNumbers bool) *restish.ContentType {
	return &restish.ContentType{
		Name: "json", MIMETypes: []string{"application/json"}, Suffixes: []string{"+json"},
		Quality: 1, Marshal: json.Marshal,
		Unmarshal: func(data []byte) (any, error) {
			if !json.Valid(data) {
				return nil, fmt.Errorf("invalid JSON response")
			}
			decoder := json.NewDecoder(bytes.NewReader(data))
			decoder.UseNumber()
			var body any
			if err := decoder.Decode(&body); err != nil {
				return nil, err
			}
			return normalizeNumbers(body, guardNumbers)
		},
	}
}

// Native ints work in both filter engines without rounding IDs. Fractions use
// float64; numbers outside its safe range stay lossless when not native ints.
func normalizeNumbers(value any, guarded bool) (any, error) {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			normalized, err := normalizeNumbers(item, guarded)
			if err != nil {
				return nil, err
			}
			v[key] = normalized
		}
	case []any:
		for i, item := range v {
			normalized, err := normalizeNumbers(item, guarded)
			if err != nil {
				return nil, err
			}
			v[i] = normalized
		}
	case json.Number:
		fraction, err := v.Float64()
		if guarded && (err != nil || math.Abs(fraction) > maxSafeNumber) {
			return nil, numberPrecisionError()
		}
		if integer, err := strconv.Atoi(v.String()); err == nil {
			return integer, nil
		}
		if err == nil && math.Abs(fraction) <= maxSafeNumber {
			return fraction, nil
		}
	}
	return value, nil
}
