package rag

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/datatypes"
)

// CollectSources reads only public, approved content from existing tables.
// It never writes to those tables and never selects private/secret columns.
func (r *repository) CollectSources(ctx context.Context) ([]SourceDocument, error) {
	var out []SourceDocument

	events, err := r.collectEvents(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, events...)

	blogs, err := r.collectBlogs(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, blogs...)

	faqs, err := r.collectFAQs(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, faqs...)

	pages, err := r.collectPages(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, pages...)

	site, err := r.collectSiteInfo(ctx)
	if err != nil {
		return nil, err
	}
	out = append(out, site...)

	return out, nil
}

type eventSourceRow struct {
	ID          uint
	Title       datatypes.JSON
	Description datatypes.JSON
	Location    datatypes.JSON
	StartsAt    time.Time
	Price       int
	Currency    string
}

func (r *repository) collectEvents(ctx context.Context) ([]SourceDocument, error) {
	var rows []eventSourceRow
	err := r.db.WithContext(ctx).Table("events").
		Select("id, title, description, location, starts_at, price, currency").
		Where("status = ? AND deleted_at IS NULL", "approved").
		Order("starts_at ASC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("collect events: %w", err)
	}

	var out []SourceDocument
	for _, row := range rows {
		titles := localizedValues(row.Title)
		descriptions := localizedValues(row.Description)
		locations := localizedValues(row.Location)
		langs := languagesOf(titles, descriptions, locations)
		meta, _ := json.Marshal(map[string]any{
			"starts_at": row.StartsAt.Format(time.RFC3339),
			"price":     row.Price,
			"currency":  row.Currency,
		})
		id := row.ID
		for _, lang := range langs {
			title := pickLocalized(titles, lang)
			if title == "" {
				title = fmt.Sprintf("Event #%d", row.ID)
			}
			parts := []string{
				"Event: " + title,
				"Date: " + row.StartsAt.Format("Monday, 02 January 2006 at 15:04 MST"),
				"Location: " + pickLocalized(locations, lang),
				"Price: " + fmt.Sprintf("%d %s", row.Price, row.Currency),
			}
			if desc := pickLocalized(descriptions, lang); desc != "" {
				parts = append(parts, "Description: "+desc)
			}
			out = append(out, SourceDocument{
				SourceKey:  fmt.Sprintf("event:%d:%s", row.ID, lang),
				Title:      title,
				SourceType: SourceTypeEvent,
				SourceID:   &id,
				SourceURL:  fmt.Sprintf("/events/%d", row.ID),
				Language:   lang,
				Content:    strings.Join(parts, "\n"),
				Metadata:   datatypes.JSON(meta),
			})
		}
	}
	return out, nil
}

type blogSourceRow struct {
	ID               uint
	Title            datatypes.JSON
	ShortDescription datatypes.JSON
	LongDescription  datatypes.JSON
	Slug             string
}

func (r *repository) collectBlogs(ctx context.Context) ([]SourceDocument, error) {
	var rows []blogSourceRow
	err := r.db.WithContext(ctx).Table("blogs").
		Select("id, title, short_description, long_description, slug").
		Where("status = ? AND deleted_at IS NULL", "approved").
		Order("created_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("collect blogs: %w", err)
	}

	var out []SourceDocument
	for _, row := range rows {
		titles := localizedValues(row.Title)
		shorts := localizedValues(row.ShortDescription)
		longs := localizedValues(row.LongDescription)
		langs := languagesOf(titles, shorts, longs)
		meta, _ := json.Marshal(map[string]any{"slug": row.Slug})
		id := row.ID
		for _, lang := range langs {
			title := pickLocalized(titles, lang)
			if title == "" {
				title = fmt.Sprintf("Blog #%d", row.ID)
			}
			parts := []string{"Article: " + title}
			if s := pickLocalized(shorts, lang); s != "" {
				parts = append(parts, "Summary: "+s)
			}
			if l := pickLocalized(longs, lang); l != "" {
				parts = append(parts, "Content: "+l)
			}
			out = append(out, SourceDocument{
				SourceKey:  fmt.Sprintf("blog:%d:%s", row.ID, lang),
				Title:      title,
				SourceType: SourceTypeBlog,
				SourceID:   &id,
				SourceURL:  fmt.Sprintf("/blog/%d", row.ID),
				Language:   lang,
				Content:    strings.Join(parts, "\n\n"),
				Metadata:   datatypes.JSON(meta),
			})
		}
	}
	return out, nil
}

type faqSourceRow struct {
	ID       uint
	Question string
	Answer   string
}

func (r *repository) collectFAQs(ctx context.Context) ([]SourceDocument, error) {
	var rows []faqSourceRow
	err := r.db.WithContext(ctx).Table("faqs").
		Select("id, question, answer").
		Where("is_active = ? AND deleted_at IS NULL", true).
		Order("sort_order ASC, created_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("collect faqs: %w", err)
	}

	out := make([]SourceDocument, 0, len(rows))
	for _, row := range rows {
		q := strings.TrimSpace(row.Question)
		a := strings.TrimSpace(row.Answer)
		if q == "" || a == "" {
			continue
		}
		id := row.ID
		out = append(out, SourceDocument{
			SourceKey:  fmt.Sprintf("faq:%d:en", row.ID),
			Title:      truncateRunes(q, 180),
			SourceType: SourceTypeFAQ,
			SourceID:   &id,
			SourceURL:  "/faq",
			Language:   "en",
			Content:    "Question: " + q + "\nAnswer: " + a,
		})
	}
	return out, nil
}

type pageSourceRow struct {
	ID      uint
	Slug    string
	Content datatypes.JSON
}

func (r *repository) collectPages(ctx context.Context) ([]SourceDocument, error) {
	var rows []pageSourceRow
	err := r.db.WithContext(ctx).Table("page_settings").
		Select("id, slug, content").
		Where("deleted_at IS NULL").
		Order("id ASC").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("collect page settings: %w", err)
	}

	var out []SourceDocument
	for _, row := range rows {
		slug := strings.Trim(strings.TrimSpace(row.Slug), "/")
		if slug == "" {
			continue
		}
		var parsed any
		if len(row.Content) > 0 {
			_ = json.Unmarshal(row.Content, &parsed)
		}
		buckets := map[string][]string{}
		collectLocalizedStrings(parsed, "en", buckets)

		urlPath := "/" + slug
		if slug == "home" {
			urlPath = "/"
		}
		id := row.ID
		langs := make([]string, 0, len(buckets))
		for lang := range buckets {
			langs = append(langs, lang)
		}
		sort.Strings(langs)
		for _, lang := range langs {
			texts := dedupeStrings(buckets[lang])
			if len(texts) == 0 {
				continue
			}
			out = append(out, SourceDocument{
				SourceKey:  fmt.Sprintf("page:%d:%s", row.ID, lang),
				Title:      "Page: " + slug,
				SourceType: SourceTypePage,
				SourceID:   &id,
				SourceURL:  urlPath,
				Language:   lang,
				Content:    fmt.Sprintf("Page: %s\n\n%s", slug, strings.Join(texts, "\n")),
			})
		}
	}
	return out, nil
}

type siteSourceRow struct {
	ID              uint
	SiteName        string
	SiteEmail       string
	SitePhone       string
	SiteAddress     string
	SiteDescription string
	SiteFooter      string
	SocialMediaLink datatypes.JSON `gorm:"column:social_media_link"`
}

func (r *repository) collectSiteInfo(ctx context.Context) ([]SourceDocument, error) {
	var rows []siteSourceRow
	err := r.db.WithContext(ctx).Table("settings").
		Select("id, site_name, site_email, site_phone, site_address, site_description, site_footer, social_media_link").
		Where("deleted_at IS NULL").
		Order("id ASC").
		Limit(1).
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("collect site settings: %w", err)
	}
	if len(rows) == 0 {
		return nil, nil
	}
	row := rows[0]
	parts := make([]string, 0, 10)
	add := func(label, value string) {
		if v := strings.TrimSpace(value); v != "" {
			parts = append(parts, label+": "+v)
		}
	}
	add("Site name", row.SiteName)
	add("About", row.SiteDescription)
	add("Email", row.SiteEmail)
	add("Phone", row.SitePhone)
	add("Address", row.SiteAddress)
	add("Footer", row.SiteFooter)

	var rawLinks []map[string]any
	if len(row.SocialMediaLink) > 0 {
		_ = json.Unmarshal(row.SocialMediaLink, &rawLinks)
	}
	for _, link := range rawLinks {
		name, _ := link["Name"].(string)
		if name == "" {
			name, _ = link["name"].(string)
		}
		url, _ := link["Link"].(string)
		if url == "" {
			url, _ = link["link"].(string)
		}
		if strings.TrimSpace(name) != "" && strings.TrimSpace(url) != "" {
			parts = append(parts, fmt.Sprintf("Social (%s): %s", strings.TrimSpace(name), strings.TrimSpace(url)))
		}
	}
	if len(parts) == 0 {
		return nil, nil
	}
	id := row.ID
	return []SourceDocument{{
		SourceKey:  fmt.Sprintf("site:%d:en", row.ID),
		Title:      "Site information",
		SourceType: SourceTypeSite,
		SourceID:   &id,
		SourceURL:  "/",
		Language:   "en",
		Content:    strings.Join(parts, "\n"),
	}}, nil
}

func localizedValues(raw datatypes.JSON) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	var values map[string]any
	if err := json.Unmarshal(raw, &values); err != nil {
		return out
	}
	for k, v := range values {
		if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(s)
		}
	}
	return out
}

func languagesOf(maps ...map[string]string) []string {
	seen := map[string]bool{}
	for _, m := range maps {
		for lang, value := range m {
			if strings.TrimSpace(value) != "" {
				seen[lang] = true
			}
		}
	}
	if len(seen) == 0 {
		return []string{"en"}
	}
	langs := make([]string, 0, len(seen))
	for lang := range seen {
		langs = append(langs, lang)
	}
	sort.Slice(langs, func(i, j int) bool {
		if langs[i] == "en" {
			return true
		}
		if langs[j] == "en" {
			return false
		}
		return langs[i] < langs[j]
	})
	return langs
}

func pickLocalized(values map[string]string, lang string) string {
	if v := strings.TrimSpace(values[lang]); v != "" {
		return v
	}
	if v := strings.TrimSpace(values["en"]); v != "" {
		return v
	}
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if v := strings.TrimSpace(values[k]); v != "" {
			return v
		}
	}
	return ""
}

func isLanguageKey(key string) bool {
	if len(key) < 2 || len(key) > 10 {
		return false
	}
	for _, r := range key {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// collectLocalizedStrings walks arbitrary page-settings JSON. Maps whose keys
// look like language codes ({ "en": "...", "bn": "..." }) are split into
// per-language buckets; other strings fall back to defaultLang.
func collectLocalizedStrings(v any, defaultLang string, out map[string][]string) {
	switch node := v.(type) {
	case string:
		if s := strings.TrimSpace(node); s != "" {
			out[defaultLang] = append(out[defaultLang], s)
		}
	case []any:
		for _, item := range node {
			collectLocalizedStrings(item, defaultLang, out)
		}
	case map[string]any:
		localized := false
		for k, val := range node {
			if _, ok := val.(string); ok && isLanguageKey(k) {
				localized = true
				break
			}
		}
		if localized {
			for k, val := range node {
				if s, ok := val.(string); ok && isLanguageKey(k) && strings.TrimSpace(s) != "" {
					lang := strings.ToLower(k)
					out[lang] = append(out[lang], strings.TrimSpace(s))
				} else if !ok {
					collectLocalizedStrings(val, defaultLang, out)
				}
			}
			return
		}
		keys := make([]string, 0, len(node))
		for k := range node {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			collectLocalizedStrings(node[k], defaultLang, out)
		}
	}
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
