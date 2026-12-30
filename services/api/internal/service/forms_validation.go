package service

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type FormError struct {
	Status  int    `json:"-"`
	Message string `json:"-"`
	Reason  string `json:"reason"`
	FieldID string `json:"field_id,omitempty"`
}

func (e *FormError) Error() string { return e.Message }
func formInvalid(message string) error {
	return &FormError{Status: 400, Reason: "invalid", Message: message}
}
func formConflict(reason, message string) error {
	return &FormError{Status: 409, Reason: reason, Message: message}
}

type FormDesign struct {
	SchemaVersion  int         `json:"schema_version"`
	Title          string      `json:"title"`
	Description    string      `json:"description,omitempty"`
	EventInfo      string      `json:"event_info,omitempty"`
	AccentColor    string      `json:"accent_color,omitempty"`
	Blocks         []FormBlock `json:"blocks"`
	Rules          FormRules   `json:"rules"`
	SubmitLabel    string      `json:"submit_label,omitempty"`
	SuccessMessage string      `json:"success_message,omitempty"`
	SuccessLabel   string      `json:"success_label,omitempty"`
	SuccessURL     string      `json:"success_url,omitempty"`
}
type FormRules struct {
	Access        string   `json:"access"`
	UniqueBy      []string `json:"unique_by"`
	Capacity      int      `json:"capacity"`
	StartsAt      string   `json:"starts_at,omitempty"`
	EndsAt        string   `json:"ends_at,omitempty"`
	ShowRemaining bool     `json:"show_remaining,omitempty"`
	Captcha       *bool    `json:"captcha,omitempty"`
	RetentionDays int      `json:"retention_days,omitempty"`
}
type FormOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}
type FormSlide struct {
	URL  string `json:"url"`
	Alt  string `json:"alt,omitempty"`
	Link string `json:"link,omitempty"`
}
type FormBlock struct {
	ID           string       `json:"id"`
	Type         string       `json:"type"`
	Label        string       `json:"label,omitempty"`
	Placeholder  string       `json:"placeholder,omitempty"`
	Help         string       `json:"help,omitempty"`
	Required     bool         `json:"required,omitempty"`
	Min          any          `json:"min,omitempty"`
	Max          any          `json:"max,omitempty"`
	MinLength    int          `json:"min_length,omitempty"`
	MaxLength    int          `json:"max_length,omitempty"`
	Integer      bool         `json:"integer,omitempty"`
	Options      []FormOption `json:"options,omitempty"`
	DefaultValue any          `json:"default_value,omitempty"`
	URL          string       `json:"url,omitempty"`
	Slides       []FormSlide  `json:"slides,omitempty"`
	Ratio        string       `json:"ratio,omitempty"`
	Fit          string       `json:"fit,omitempty"`
	IntervalMS   *int         `json:"interval_ms,omitempty"`
}

var (
	formIDPattern     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
	formColorPattern  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	formPhonePattern  = regexp.MustCompile(`^\+?[0-9]{7,15}$`)
	formMailPattern   = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	formNumberPattern = regexp.MustCompile(`^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[Ee][+-]?[0-9]+)?$`)
)

func validFormID(id string) bool {
	return formIDPattern.MatchString(id) && !slices.Contains([]string{"user_id", "__proto__", "prototype", "constructor"}, id)
}
func validFormLink(raw string, image bool) bool {
	if raw == "" {
		return true
	}
	if len(raw) > 4096 || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" {
		return false
	}
	// Reject encoded control characters and ambiguous protocol-relative paths.
	decoded, err := url.PathUnescape(raw)
	if err != nil || strings.Contains(decoded, "\\") || strings.IndexFunc(decoded, unicode.IsControl) >= 0 || strings.HasPrefix(decoded, "//") {
		return false
	}
	if strings.HasPrefix(raw, "/") {
		return u.Host == "" && u.Scheme == ""
	}
	if u.Hostname() == "" {
		return false
	}
	return u.Scheme == "https" || (image && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}
func (b FormBlock) displayOnly() bool {
	return b.Type == "carousel" || b.Type == "description" || b.Type == "heading"
}
func (b FormBlock) invalid(message string) error {
	return &FormError{Status: 400, Reason: "field_invalid", FieldID: b.ID, Message: strings.TrimSpace(b.Label + " " + message)}
}
func formDate(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil
	}
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return nil, formInvalid("请填写有效的报名时间")
	}
	return &v, nil
}
func (d *FormDesign) validate(publish bool) error {
	d.Title = strings.TrimSpace(d.Title)
	if d.Title == "" || utf8.RuneCountInString(d.Title) > 160 {
		return formInvalid("表单标题需为 1 至 160 个字符")
	}
	if d.SchemaVersion != 1 || len(d.Blocks) > 100 {
		return formInvalid("表单版本或组件数量不正确")
	}
	if d.Blocks == nil {
		d.Blocks = []FormBlock{}
	}
	if d.Rules.UniqueBy == nil {
		d.Rules.UniqueBy = []string{}
	}
	r := d.Rules
	if r.Access != "public" && r.Access != "login" {
		return formInvalid("请选择报名方式")
	}
	if r.Capacity < 0 || r.Capacity > 100000000 || r.RetentionDays < 0 || r.RetentionDays > 36500 {
		return formInvalid("请检查名额和保留天数")
	}
	if !validFormLink(d.SuccessURL, false) || d.AccentColor != "" && !formColorPattern.MatchString(d.AccentColor) {
		return formInvalid("请检查成功页链接和主题色")
	}
	starts, err := formDate(r.StartsAt)
	if err != nil {
		return err
	}
	ends, err := formDate(r.EndsAt)
	if err != nil {
		return err
	}
	if publish && starts != nil && ends != nil && !starts.Before(*ends) {
		return formInvalid("截止时间必须晚于开始时间")
	}
	var count int
	seen := map[string]FormBlock{}
	for _, b := range d.Blocks {
		if !validFormID(b.ID) || seen[b.ID].ID != "" {
			return formInvalid("组件 ID 无效或重复")
		}
		seen[b.ID] = b
		if !b.displayOnly() {
			count++
		}
		if err := b.validate(publish); err != nil {
			return err
		}
	}
	if count > 50 || publish && count == 0 {
		return formInvalid("请设置 1 至 50 个输入字段")
	}
	if publish {
		keys := map[string]bool{}
		for _, id := range r.UniqueBy {
			if keys[id] {
				return formInvalid("去重字段重复")
			}
			keys[id] = true
			if id == "user_id" {
				if r.Access != "login" {
					return formInvalid("按账号去重需要登录后报名")
				}
			} else if b, ok := seen[id]; !ok || !b.Required || !slices.Contains([]string{"phone", "email", "wechat", "text"}, b.Type) {
				return formInvalid("去重字段必须是必填的手机、邮箱、微信号或单行文本")
			}
		}
	}
	return nil
}
func formNumber(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case string:
		if !formNumberPattern.MatchString(t) {
			return 0, false
		}
		n, e := strconv.ParseFloat(t, 64)
		return n, e == nil
	default:
		return 0, false
	}
}
func (b FormBlock) validate(publish bool) error {
	if !validFormLink(b.URL, false) {
		return b.invalid("链接仅支持站内路径或 HTTPS")
	}
	if len(b.Options) > 50 || len(b.Slides) > 6 {
		return b.invalid("选项或图片数量超过上限")
	}
	for _, s := range b.Slides {
		if !validFormLink(s.URL, true) || !validFormLink(s.Link, false) || publish && s.URL == "" {
			return b.invalid("轮播图地址或链接无效")
		}
	}
	switch b.Type {
	case "text", "textarea", "number", "phone", "email", "wechat", "radio", "checkbox", "select", "date", "region", "consent", "description", "heading", "carousel":
	default:
		return b.invalid("组件类型无效")
	}
	if !publish {
		return nil
	}
	if b.Type != "carousel" && strings.TrimSpace(b.Label) == "" {
		return b.invalid("请填写字段标题")
	}
	if b.MinLength < 0 || b.MaxLength < 0 || b.MinLength > 10000 || b.MaxLength > 10000 || b.MaxLength > 0 && b.MinLength > b.MaxLength {
		return b.invalid("长度范围无效")
	}
	if b.Type == "carousel" {
		if len(b.Slides) == 0 {
			return b.invalid("请添加轮播图片或移除该组件")
		}
		if b.IntervalMS != nil && *b.IntervalMS != 0 && (*b.IntervalMS < 1000 || *b.IntervalMS > 120000) || !slices.Contains([]string{"", "16:9", "2:1"}, b.Ratio) || !slices.Contains([]string{"", "cover", "contain"}, b.Fit) {
			return b.invalid("轮播参数无效")
		}
	}
	if b.Type == "date" {
		for _, v := range []any{b.Min, b.Max} {
			if v != nil {
				if _, e := time.Parse(time.DateOnly, fmt.Sprint(v)); e != nil {
					return b.invalid("日期范围无效")
				}
			}
		}
		if b.Min != nil && b.Max != nil && fmt.Sprint(b.Min) > fmt.Sprint(b.Max) {
			return b.invalid("日期范围无效")
		}
	} else if b.Type == "number" || b.Type == "checkbox" {
		minVal, minOK := formNumber(b.Min)
		maxVal, maxOK := formNumber(b.Max)
		if b.Min != nil && !minOK || b.Max != nil && !maxOK || minOK && maxOK && minVal > maxVal {
			return b.invalid("取值范围无效")
		}
		if b.Type == "checkbox" && (minVal < 0 || maxOK && maxVal < 1 || math.Trunc(minVal) != minVal || math.Trunc(maxVal) != maxVal || minVal > float64(len(b.Options)) || maxVal > float64(len(b.Options))) {
			return b.invalid("多选数量范围无效")
		}
	}
	if b.Type == "select" || b.Type == "radio" || b.Type == "checkbox" || b.Type == "region" && len(b.Options) > 0 {
		if len(b.Options) == 0 {
			return b.invalid("请添加选项")
		}
		ids, labels := map[string]bool{}, map[string]bool{}
		for _, o := range b.Options {
			t := strings.TrimSpace(o.Label)
			if !validFormID(o.ID) || ids[o.ID] || t == "" || labels[t] {
				return b.invalid("选项无效或重复")
			}
			ids[o.ID], labels[t] = true, true
		}
	}
	if b.DefaultValue != nil && b.DefaultValue != "" {
		if b.Type == "consent" {
			return b.invalid("同意条款不能预选")
		}
		target := b
		target.Required = false
		if _, err := target.answer(b.DefaultValue); err != nil {
			return b.invalid("请检查默认值")
		}
	}
	return nil
}

func normalizeFormPhone(s string) string { return strings.NewReplacer(" ", "", "-", "").Replace(s) }
func (b FormBlock) answer(raw any) (any, error) {
	v, ok := raw.(string)
	v = strings.TrimSpace(v)
	if raw == nil || ok && v == "" {
		if b.Required {
			return nil, b.invalid("为必填项")
		}
		return nil, nil
	}
	if b.Type == "consent" {
		checked, valid := raw.(bool)
		if !valid || b.Required && !checked {
			return nil, b.invalid("请先勾选同意")
		}
		return checked, nil
	}
	minVal, minOK := formNumber(b.Min)
	maxVal, maxOK := formNumber(b.Max)
	if b.Type == "number" {
		n, valid := formNumber(raw)
		if !valid || b.Integer && math.Trunc(n) != n || minOK && n < minVal || maxOK && n > maxVal {
			return nil, b.invalid("请输入符合范围的数字")
		}
		return n, nil
	}
	validOption := func(id string) bool {
		return slices.ContainsFunc(b.Options, func(o FormOption) bool { return o.ID == id })
	}
	if b.Type == "checkbox" {
		list, valid := raw.([]any)
		if !valid {
			return nil, b.invalid("多选格式无效")
		}
		out := []string{}
		for _, o := range list {
			id, valid := o.(string)
			if !valid || !validOption(id) || slices.Contains(out, id) {
				return nil, b.invalid("选项无效或重复")
			}
			out = append(out, id)
		}
		count := float64(len(out))
		if b.Required && count == 0 || count > 0 && minOK && count < minVal || maxOK && count > maxVal {
			return nil, b.invalid("选择数量不正确")
		}
		return out, nil
	}
	n := utf8.RuneCountInString(v)
	if !ok || strings.ContainsRune(v, 0) || n > 10000 || n < b.MinLength || b.MaxLength > 0 && n > b.MaxLength {
		return nil, b.invalid("请检查内容格式与长度")
	}
	switch b.Type {
	case "date":
		if _, err := time.Parse(time.DateOnly, v); err != nil || b.Min != nil && v < fmt.Sprint(b.Min) || b.Max != nil && v > fmt.Sprint(b.Max) {
			return nil, b.invalid("请检查日期")
		}
	case "phone":
		if !formPhonePattern.MatchString(normalizeFormPhone(v)) {
			return nil, b.invalid("请输入有效的手机号码")
		}
	case "email":
		if n > 254 || !formMailPattern.MatchString(v) {
			return nil, b.invalid("请输入有效的邮箱")
		}
	case "select", "radio", "region":
		if (b.Type != "region" || len(b.Options) > 0) && !validOption(v) {
			return nil, b.invalid("选项无效")
		}
	}
	return v, nil
}

func (d *FormDesign) answers(raw map[string]any) (map[string]any, error) {
	clean := map[string]any{}
	inputs := map[string]bool{}
	for _, b := range d.Blocks {
		if b.displayOnly() {
			continue
		}
		inputs[b.ID] = true
		val, err := b.answer(raw[b.ID])
		if err != nil {
			return nil, err
		}
		if val != nil {
			clean[b.ID] = val
		}
	}
	for id := range raw {
		if !inputs[id] {
			return nil, formInvalid("存在未知字段，请刷新表单")
		}
	}
	return clean, nil
}
