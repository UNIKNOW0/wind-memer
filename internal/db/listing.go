package db

// SecondaryKey — вторичный ключ сортировки (§7.1).
type SecondaryKey int

const (
	SortRecentlyCopied SecondaryKey = iota // last_copied_at DESC
	SortNewest                             // created_at DESC
	SortNameAsc                            // display_name ASC
	SortSizeDesc                           // file_size DESC
)

// MaxSecondaryKey — наибольший вариант вторичной сортировки (граница для
// восстановления сохранённого состояния UI, §7.2).
const MaxSecondaryKey = SortSizeDesc

var secondaryClause = map[SecondaryKey]struct {
	expr string
	desc bool
}{
	SortRecentlyCopied: {`COALESCE(last_copied_at, '1970-01-01 00:00:00')`, true},
	SortNewest:         {`created_at`, true},
	SortNameAsc:        {`COALESCE(display_name, filename) COLLATE NOCASE`, false},
	SortSizeDesc:       {`file_size`, true},
}

// Order — полная спецификация сортировки (§7.1): при RatingFirst рейтинг —
// главный ключ (rating DESC, <secondary>), иначе чистая вторичная сортировка.
// Reverse flips the direction of the secondary key (second click on the same
// sort item in the menu).
type Order struct {
	RatingFirst bool
	Secondary   SecondaryKey
	Reverse     bool
}

func (o Order) clause() string {
	c, ok := secondaryClause[o.Secondary]
	if !ok {
		c = secondaryClause[SortNewest]
	}
	dir := "DESC"
	if !c.desc {
		dir = "ASC"
	}
	if o.Reverse {
		if dir == "DESC" {
			dir = "ASC"
		} else {
			dir = "DESC"
		}
	}
	sec := c.expr + " " + dir
	if o.RatingFirst {
		return `rating DESC, ` + sec
	}
	return sec
}

// ListFiles — страница файлов с сортировкой (§7.1) для бесконечного скролла:
// пагинация пачками по 50 (Limit), смещение Offset. Без фильтра: эквивалент
// SearchFiles(nil, ...); поиск по строке запроса — SearchFiles (§8).
func (db *DB) ListFiles(order Order, limit int, offset int64) ([]File, error) {
	return db.SearchFiles(nil, order, limit, offset)
}
