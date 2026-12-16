package db

import (
	"testing"
)

// Тесты парсера запросов (§8). Парсер терпимый: всегда возвращает *ParsedQuery.

func TestParseEmptyAndSingle(t *testing.T) {
	if q := ParseSearch(""); len(q.Branches) != 0 {
		t.Errorf("empty query: want 0 branches, got %d", len(q.Branches))
	}
	q := ParseSearch("кот")
	if len(q.Branches) != 1 || len(q.Branches[0].Terms) != 1 {
		t.Fatalf("single word: %+v", q)
	}
	term := q.Branches[0].Terms[0]
	if term.Kind != TermName || term.Value != "кот" || term.Negated {
		t.Errorf("word term wrong: %+v", term)
	}
}

func TestParseTagAndNegation(t *testing.T) {
	q := ParseSearch("-#баян -screamer is:unsorted #кот")
	if len(q.Branches) != 1 || len(q.Branches[0].Terms) != 4 {
		t.Fatalf("branch/terms wrong: %+v", q)
	}
	tt := q.Branches[0].Terms
	if tt[0].Kind != TermTag || tt[0].Value != "баян" || !tt[0].Negated {
		t.Errorf("-#тэг: %+v", tt[0])
	}
	if tt[1].Kind != TermName || tt[1].Value != "screamer" || !tt[1].Negated {
		t.Errorf("-слово: %+v", tt[1])
	}
	if tt[2].Kind != TermUnsorted || tt[2].Negated {
		t.Errorf("is:unsorted: %+v", tt[2])
	}
	if tt[3].Kind != TermTag || tt[3].Value != "кот" || tt[3].Negated {
		t.Errorf("#тэг: %+v", tt[3])
	}
}

func TestParseOrBranches(t *testing.T) {
	q := ParseSearch("a b OR c d")
	if len(q.Branches) != 2 {
		t.Fatalf("want 2 branches, got %d: %+v", len(q.Branches), q)
	}
	if len(q.Branches[0].Terms) != 2 || len(q.Branches[1].Terms) != 2 {
		t.Errorf("branch sizes wrong: %+v", q.Branches)
	}
	// OR — только точное верхнее регистром; lowercase 'or' — обычное слово.
	q = ParseSearch("a or b")
	if len(q.Branches) != 1 || len(q.Branches[0].Terms) != 3 {
		t.Errorf("'or' should be a word: %+v", q)
	}
	// Ведущий/повторяющийся OR — пустые ветви отбрасываются.
	q = ParseSearch("OR a b")
	if len(q.Branches) != 1 || len(q.Branches[0].Terms) != 2 {
		t.Errorf("leading OR: %+v", q)
	}
	q = ParseSearch("a OR OR b")
	if len(q.Branches) != 2 {
		t.Errorf("double OR: %+v", q)
	}
}

func TestParseQuotedPhrase(t *testing.T) {
	q := ParseSearch(`"two words" x`)
	if len(q.Branches) != 1 || len(q.Branches[0].Terms) != 2 {
		t.Fatalf("quoted phrase: %+v", q)
	}
	if q.Branches[0].Terms[0].Value != "two words" || q.Branches[0].Terms[0].Kind != TermName {
		t.Errorf("phrase term wrong: %+v", q.Branches[0].Terms[0])
	}
	// Нечётная кавычка — до конца строки.
	q = ParseSearch(`"open`)
	if len(q.Branches) != 1 || q.Branches[0].Terms[0].Value != "open" {
		t.Errorf("unclosed quote: %+v", q)
	}
}

func TestParseShortTokenStaysName(t *testing.T) {
	// Решение о LIKE (токены <3 символов) принимается на SQL-уровне, парсер
	// оставляет терм именем.
	q := ParseSearch("ко")
	if len(q.Branches) != 1 || q.Branches[0].Terms[0].Kind != TermName {
		t.Errorf("short token: %+v", q)
	}
}

func idsOf(files []File) map[int64]bool {
	out := make(map[int64]bool, len(files))
	for _, f := range files {
		out[f.ID] = true
	}
	return out
}

// seedSearchDB — базовый набор файлов для тестов поиска.
func seedSearchDB(t *testing.T, d *DB) map[string]File {
	t.Helper()
	m := map[string]File{}
	add := func(key, path string, display *string, rating int, tags ...string) File {
		f := seedFile(t, d, path, MediaImage, display, rating)
		if len(tags) > 0 {
			if err := d.SetFileTags(f.ID, tags); err != nil {
				t.Fatalf("SetFileTags %s: %v", key, err)
			}
		}
		m[key] = f
		return f
	}
	add("microwave", "/m/кот орёт на микроволновку.mp4", nil, 5, "кот", "жиза")
	add("bass", "/m/bass boosted.mp3", ptr("Басс бустед"), 9, "бас")
	add("screamer", "/m/screamer fail.png", nil, 0) // без тегов и имени → unsorted
	add("dog", "/m/dog running.jpg", ptr("собака бежит"), 3, "собака")
	return m
}

func searchIDs(t *testing.T, d *DB, query string) map[int64]bool {
	t.Helper()
	rows, err := d.SearchFiles(ParseSearch(query), Order{Secondary: SortNameAsc}, 1000, 0)
	if err != nil {
		t.Fatalf("SearchFiles %q: %v", query, err)
	}
	return idsOf(rows)
}

func assertIDs(t *testing.T, got map[int64]bool, want []int64) {
	t.Helper()
	wantSet := make(map[int64]bool, len(want))
	for _, id := range want {
		wantSet[id] = true
	}
	if len(got) != len(wantSet) {
		t.Fatalf("want ids %v (set %d), got %v", want, len(wantSet), got)
	}
	for id := range got {
		if !wantSet[id] {
			t.Errorf("unexpected id %d in %v, want only %v", id, got, want)
		}
	}
}

func TestSearchFTSSubstring(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)

	// Подстрока в оригинальном имени (trigram, независимо от разделителей).
	assertIDs(t, searchIDs(t, d, "орёт"), []int64{m["microwave"].ID})
	// Подстрока в кастомном имени.
	assertIDs(t, searchIDs(t, d, "бустед"), []int64{m["bass"].ID})
	// Фраза в кавычках через несколько слов (FTS5-фраза).
	assertIDs(t, searchIDs(t, d, `"собака бежит"`), []int64{m["dog"].ID})
}

func TestSearchShortTokenLikeFallback(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)

	// Токен <3 символов: LIKE по filename, display_name и тегам (trigram не ищет).
	assertIDs(t, searchIDs(t, d, "ба"), []int64{m["dog"].ID, m["bass"].ID}) // display «собака» + тег «бас»
	// Отрицание короткого токена.
	got := searchIDs(t, d, "-screamer")
	if got[m["screamer"].ID] || len(got) != 3 {
		t.Errorf("-screamer: want all except screamer, got %v", got)
	}
}

func TestSearchPlainWordMatchesTags(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)

	// A plain word (no '#') matches tag names too: «жиза» is only a tag.
	assertIDs(t, searchIDs(t, d, "жиза"), []int64{m["microwave"].ID})
	// Negated plain word excludes files that carry the tag.
	got := searchIDs(t, d, "-жиза")
	if got[m["microwave"].ID] || len(got) != 3 {
		t.Errorf("-жиза: want all except microwave, got %v", got)
	}
	// Plain word found by tag for a short token as well.
	assertIDs(t, searchIDs(t, d, "бо"), []int64{}) // no tag or name contains «бо»
}

func TestSearchTagsAndOrUnion(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)

	assertIDs(t, searchIDs(t, d, "#кот"), []int64{m["microwave"].ID})

	// Файл с обоими тегами из OR-ветвей — проверка, что UNION ALL не дублирует id.
	if err := d.SetFileTags(m["screamer"].ID, []string{"собака", "бас"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}
	got := searchIDs(t, d, "#собака OR #бас")
	if len(got) != 3 || !got[m["dog"].ID] || !got[m["bass"].ID] || !got[m["screamer"].ID] {
		t.Errorf("OR-ветви: want dog+bass+screamer (каждый по разу), got %v", got)
	}
	// Тег без учёта регистра (COLLATE NOCASE): латиница в разных кейсах.
	kot := seedFile(t, d, "/m/kot latin.png", MediaImage, nil, 0)
	if err := d.SetFileTags(kot.ID, []string{"Kot"}); err != nil {
		t.Fatalf("SetFileTags Kot: %v", err)
	}
	assertIDs(t, searchIDs(t, d, "#kot"), []int64{kot.ID})
	assertIDs(t, searchIDs(t, d, "#KOT"), []int64{kot.ID})

	// Отрицание тега.
	got = searchIDs(t, d, "-#жиза")
	if len(got) != 4 || got[m["microwave"].ID] {
		t.Errorf("-#жиза: want all except microwave (4 файла), got %v", got)
	}
}

func TestSearchUnsortedFilter(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)

	assertIDs(t, searchIDs(t, d, "is:unsorted"), []int64{m["screamer"].ID})
	got := searchIDs(t, d, "-is:unsorted")
	if len(got) != 3 || got[m["screamer"].ID] {
		t.Errorf("-is:unsorted: want all except screamer, got %v", got)
	}
	// AND-комбинация: тег + слово в имени.
	assertIDs(t, searchIDs(t, d, "#жиза микроволновку"), []int64{m["microwave"].ID})
	if ids := searchIDs(t, d, "#жиза собака"); len(ids) != 0 {
		t.Errorf("#жиза AND собака: want empty (AND), got %v", ids)
	}
}

func TestSearchLikeEscaping(t *testing.T) {
	d := openTestDB(t)
	_ = seedSearchDB(t, d)
	f5 := seedFile(t, d, "/m/100%.png", MediaImage, nil, 0)

	// '%' и '_' — литералы, а не LIKE-джокеры: короткий токен идёт через LIKE.
	assertIDs(t, searchIDs(t, d, "%"), []int64{f5.ID})
	assertIDs(t, searchIDs(t, d, "_"), []int64{}) // подчёркивание нигде нет
	// FTS-путь (≥3 символов): '%' — обычная буква фразы.
	assertIDs(t, searchIDs(t, d, "100%"), []int64{f5.ID})
}

func TestSearchOrderingAndPagination(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)

	// LIKE-запрос по расширению + рейтинг как главный ключ (§7.1).
	rows, err := d.SearchFiles(ParseSearch("mp"), Order{RatingFirst: true}, 50, 0)
	if err != nil {
		t.Fatalf("search mp: %v", err)
	}
	if len(rows) != 2 || rows[0].ID != m["bass"].ID || rows[1].ID != m["microwave"].ID {
		t.Errorf("rating DESC within filter wrong: %+v", rows)
	}
	// Пагинация поверх фильтра.
	rows, _ = d.SearchFiles(ParseSearch("mp"), Order{RatingFirst: true}, 1, 1)
	if len(rows) != 1 || rows[0].ID != m["microwave"].ID {
		t.Errorf("pagination offset=1 wrong: %+v", rows)
	}
}

func TestSearchTagsAutocomplete(t *testing.T) {
	d := openTestDB(t)
	m := seedSearchDB(t, d)
	if err := d.SetFileTags(m["dog"].ID, []string{"собака", "KoT"}); err != nil {
		t.Fatalf("SetFileTags: %v", err)
	}

	// Префикс без учёта регистра (ASCII), топ по частоте.
	tags, err := d.SearchTags("kot", 10)
	if err != nil {
		t.Fatalf("SearchTags kot: %v", err)
	}
	var names []string
	for _, tg := range tags {
		names = append(names, tg.Name)
	}
	found := false
	for _, n := range names {
		if n == "KoT" {
			found = true
		}
	}
	if !found || len(tags) != 1 {
		t.Errorf("SearchTags kot: want [KoT], got %v", names)
	}

	// Пустой префикс — топ-10 по частоте; лимит соблюдается.
	all, err := d.SearchTags("", 3)
	if err != nil || len(all) > 3 {
		t.Errorf("SearchTags top-N: %v (err %v)", all, err)
	}

	// Спецсимволы LIKE экранируются: '%' как префикс не матчит всё.
	pct, err := d.SearchTags("%", 10)
	if err != nil || len(pct) != 0 {
		t.Errorf("SearchTags '%%': want none, got %v (err %v)", pct, err)
	}
}
