package db

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Слой поиска (§8): парсер строки запроса и сборка SQL.
//
// Грамматика:
//   - пробел — разделитель условий, логика внутри ветви — AND;
//   - ключевое слово OR (только в верхнем регистре) разделяет топ-уровневые ветви;
//   - префикс '-' — отрицание условия;
//   - #тег — фильтр по тегам; is:unsorted — файлы без тегов и кастомного имени;
//   - "фраза в кавычках" — один терм (точная подстрока через FTS5);
//   - слова ≥3 символов → FTS5-фраза (trigram, подстроки независимо от разделителей),
//     короче 3 → LIKE-fallback по filename/display_name (документированное
//     ограничение trigram-токенизатора).

// TermKind — тип условия.
type TermKind int

const (
	TermName     TermKind = iota // слово: FTS5-фраза или LIKE (<3 символов)
	TermTag                      // #тег
	TermUnsorted                 // is:unsorted
)

// Term — одно условие запроса.
type Term struct {
	Kind    TermKind
	Value   string // текст поиска / имя тега (пусто для is:unsorted)
	Negated bool   // префикс '-' (§8)
}

// Branch — группа условий, связанных AND; ветви объединяются OR (§8).
type Branch struct{ Terms []Term }

// ParsedQuery — разобранный запрос. Пустой (нет ветвей) = без фильтра.
type ParsedQuery struct {
	Branches []Branch
}

// ParseSearch разбирает строку поиска по §8. Парсер терпимый: неизвестные
// токены считаются именами, пустые OR-ветви отбрасываются; ошибок не бывает.
func ParseSearch(query string) *ParsedQuery {
	q := &ParsedQuery{}
	var branch Branch
	flush := func() {
		if len(branch.Terms) > 0 {
			q.Branches = append(q.Branches, branch)
			branch = Branch{}
		}
	}
	for _, tok := range tokenizeQuery(query) {
		if tok == "OR" { // только точное верхнее: lowercase 'or' — обычное слово
			flush()
			continue
		}
		negated, body := false, tok
		if strings.HasPrefix(tok, "-") && len(tok) > 1 {
			negated = true
			body = tok[1:]
		}
		switch {
		case body == "": // одиночный '-' — игнорируем
		case strings.HasPrefix(body, "#") && len(body) > 1:
			branch.Terms = append(branch.Terms, Term{Kind: TermTag, Value: body[1:], Negated: negated})
		case body == "is:unsorted":
			branch.Terms = append(branch.Terms, Term{Kind: TermUnsorted, Negated: negated})
		default:
			branch.Terms = append(branch.Terms, Term{Kind: TermName, Value: body, Negated: negated})
		}
	}
	flush()
	return q
}

// tokenizeQuery — разбиение на токены: по пробельным символам; кавычки "…"
// объединяют произвольные подстроки (включая пробелы) в один терм. Нечётная
// кавычка — остаток строки до конца считается фразой.
func tokenizeQuery(query string) []string {
	var out []string
	rest := strings.TrimSpace(query)
	for len(rest) > 0 {
		if rest[0] == '"' {
			end := strings.IndexByte(rest[1:], '"')
			if end < 0 {
				out = append(out, rest[1:]) // кавычка не закрыта — до конца строки
				break
			}
			out = append(out, rest[1:1+end])
			rest = strings.TrimSpace(rest[end+2:])
			continue
		}
		sp := strings.IndexFunc(rest, unicode.IsSpace)
		if sp < 0 {
			out = append(out, rest)
			break
		}
		out = append(out, rest[:sp])
		rest = strings.TrimSpace(rest[sp+1:])
	}
	return out
}

// ftsPhrase — FTS5-запрос «точная подстрока»: фраза в двойных кавычках,
// внутренние кавычки экранируются удвоением (синтаксис FTS5).
func ftsPhrase(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// likeEscape — экранирование спецсимволов LIKE (\, %, _) для ESCAPE '\'.
func likeEscape(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// termSQL — SQL-условие одного терма относительно таблицы files (§8).
func (t Term) sql() (string, []any) {
	var cond string
	var args []any
	switch t.Kind {
	case TermTag:
		cond = `EXISTS (SELECT 1 FROM file_tags ft JOIN tags tg ON tg.id = ft.tag_id
			WHERE ft.file_id = files.id AND tg.name = ? COLLATE NOCASE)`
		args = append(args, t.Value)
	case TermUnsorted:
		// §8: файлы без тегов и без кастомного имени.
		cond = `(NOT EXISTS (SELECT 1 FROM file_tags ft WHERE ft.file_id = files.id)
			AND files.display_name IS NULL)`
	default: // TermName: file name / display name OR any tag name
		tagCond := `EXISTS (SELECT 1 FROM file_tags ft JOIN tags tg ON tg.id = ft.tag_id
			WHERE ft.file_id = files.id AND tg.name LIKE ? ESCAPE '\')`
		if utf8.RuneCountInString(t.Value) >= 3 {
			// FTS5 trigram: подстрока независимо от разделителей.
			cond = `(files.id IN (SELECT rowid FROM memes_fts WHERE memes_fts MATCH ?) OR ` + tagCond + `)`
			args = append(args, ftsPhrase(t.Value), "%"+likeEscape(t.Value)+"%")
		} else {
			// Trigram не ищет строки короче 3 символов — LIKE по обеим колонкам имён.
			pat := "%" + likeEscape(t.Value) + "%"
			cond = `(files.filename LIKE ? ESCAPE '\' OR COALESCE(files.display_name, '') LIKE ? ESCAPE '\' OR ` + tagCond + `)`
			args = append(args, pat, pat, pat)
		}
	}
	if t.Negated {
		cond = `NOT (` + cond + `)`
	}
	return cond, args
}

// SearchFiles — файлы по поисковому запросу с сортировкой (§7.1) и пагинацией.
// Пустой запрос (nil или без ветвей) — все файлы: эквивалент ListFiles.
// Топ-уровневые OR-ветви объединяются UNION ALL по id; внешний запрос
// обходит files один раз, поэтому дубликаты исключены и пагинация корректна.
func (db *DB) SearchFiles(q *ParsedQuery, order Order, limit int, offset int64) ([]File, error) {
	if limit <= 0 || limit > 1000 {
		limit = 50
	}
	var where string
	var args []any
	if q != nil && len(q.Branches) > 0 {
		conds := make([]string, 0, len(q.Branches))
		for _, b := range q.Branches {
			parts := make([]string, 0, len(b.Terms))
			for _, t := range b.Terms {
				c, a := t.sql()
				parts = append(parts, c)
				args = append(args, a...)
			}
			conds = append(conds, strings.Join(parts, " AND "))
		}
		switch len(conds) {
		case 1:
			where = " WHERE " + conds[0]
		default:
			union := make([]string, len(conds))
			for i, c := range conds {
				union[i] = `SELECT id FROM files WHERE (` + c + `)`
			}
			where = " WHERE id IN (" + strings.Join(union, " UNION ALL ") + ")"
		}
	}

	query := `SELECT ` + fileColumns + ` FROM files` + where +
		` ORDER BY ` + order.clause() + ` LIMIT ? OFFSET ?`
	args = append(args, limit, offset)

	rows, err := db.sql.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("db: search files: %w", err)
	}
	defer rows.Close()

	var out []File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan file row: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
