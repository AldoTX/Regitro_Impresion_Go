package pricing

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

type Rule struct {
	Name           string  `json:"name"`
	PrinterPattern string  `json:"printer_pattern"`
	MatchUser      string  `json:"match_user"`
	MatchMachine   string  `json:"match_machine"`
	ColorPrice     float64 `json:"color_price"`
	BWPrice        float64 `json:"bw_price"`
	ColorPerPage   float64 `json:"color_per_page"`
	BWPerPage      float64 `json:"bw_per_page"`
	FixedCost      float64 `json:"fixed_cost"`
	MinCost        float64 `json:"min_cost"`
	MaxCost        float64 `json:"max_cost"`
}

type PricingRules struct {
	mu            sync.RWMutex
	Rules         []Rule    `json:"rules"`
	DefaultBW     float64   `json:"default_bw"`
	DefaultColor  float64   `json:"default_color"`
	DefaultPerBW  float64   `json:"default_per_page_bw"`
	DefaultPerCol float64   `json:"default_per_page_color"`
	Currency      string    `json:"currency"`
	LastModified  time.Time `json:"last_modified"`
	filePath      string
}

func (p *PricingRules) GetCurrency() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.Currency
}

func (p *PricingRules) GetRules() []Rule {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.Rules
}

func LoadRules(path string) (*PricingRules, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("leer archivo de reglas: %w", err)
	}

	var rules PricingRules
	if err := json.Unmarshal(data, &rules); err != nil {
		return nil, fmt.Errorf("parsear reglas JSON: %w", err)
	}

	rules.filePath = path
	rules.LastModified = time.Now()
	return &rules, nil
}

func LoadRulesOrDefault(path string) *PricingRules {
	rules, err := LoadRules(path)
	if err != nil {
		return &PricingRules{
			Rules:         []Rule{},
			DefaultBW:     0.05,
			DefaultColor:  0.15,
			DefaultPerBW:  0.02,
			DefaultPerCol: 0.08,
			Currency:      "USD",
			LastModified:  time.Now(),
		}
	}
	return rules
}

func (p *PricingRules) Reload() error {
	if p.filePath == "" {
		return nil
	}
	newRules, err := LoadRules(p.filePath)
	if err != nil {
		return err
	}
	p.mu.Lock()
	p.Rules = newRules.Rules
	p.DefaultBW = newRules.DefaultBW
	p.DefaultColor = newRules.DefaultColor
	p.DefaultPerBW = newRules.DefaultPerBW
	p.DefaultPerCol = newRules.DefaultPerCol
	p.Currency = newRules.Currency
	p.LastModified = time.Now()
	p.mu.Unlock()
	return nil
}

func (p *PricingRules) Calculate(printerName, userName, machineName string, pages uint32, isColor bool) float64 {
	p.mu.RLock()
	defer p.mu.RUnlock()

	var matchedRule *Rule
	for i := range p.Rules {
		r := &p.Rules[i]
		if !matchesPattern(printerName, r.PrinterPattern) {
			continue
		}
		if r.MatchUser != "" && !strings.Contains(strings.ToLower(userName), strings.ToLower(r.MatchUser)) {
			continue
		}
		if r.MatchMachine != "" && !strings.Contains(strings.ToLower(machineName), strings.ToLower(r.MatchMachine)) {
			continue
		}
		matchedRule = r
		break
	}

	var basePrice, perPage float64
	if matchedRule != nil {
		if isColor {
			basePrice = matchedRule.ColorPrice
			perPage = matchedRule.ColorPerPage
		} else {
			basePrice = matchedRule.BWPrice
			perPage = matchedRule.BWPerPage
		}
		if basePrice == 0 && perPage == 0 {
			basePrice = matchedRule.FixedCost
		}
	} else {
		if isColor {
			basePrice = p.DefaultColor
			perPage = p.DefaultPerCol
		} else {
			basePrice = p.DefaultBW
			perPage = p.DefaultPerBW
		}
	}

	cost := basePrice + (perPage * float64(pages))

	if matchedRule != nil && matchedRule.MinCost > 0 && cost < matchedRule.MinCost {
		cost = matchedRule.MinCost
	}
	if matchedRule != nil && matchedRule.MaxCost > 0 && cost > matchedRule.MaxCost {
		cost = matchedRule.MaxCost
	}

	return roundCost(cost)
}

func (p *PricingRules) FormatCost(cost float64) string {
	return fmt.Sprintf("%.2f %s", cost, p.Currency)
}

func matchesPattern(name, pattern string) bool {
	if pattern == "" || pattern == "*" {
		return true
	}
	if strings.Contains(pattern, "*") {
		pattern = strings.ReplaceAll(pattern, "*", ".*")
		matched, _ := matchesRegex(name, pattern)
		return matched
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(pattern))
}

func matchesRegex(s, pattern string) (bool, error) {
	re, err := compileSimpleRegex(pattern)
	if err != nil {
		return false, err
	}
	return re.MatchString(s), nil
}

func compileSimpleRegex(pattern string) (*simpleRegex, error) {
	return &simpleRegex{pattern: pattern}, nil
}

type simpleRegex struct {
	pattern string
}

func (r *simpleRegex) MatchString(s string) bool {
	return strings.Contains(s, strings.TrimSuffix(strings.TrimPrefix(r.pattern, ".*"), ".*"))
}

func roundCost(c float64) float64 {
	return float64(int(c*100+0.5)) / 100
}
