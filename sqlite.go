package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"unicode"

	"github.com/gojp/kana"
	_ "modernc.org/sqlite"
)

type DB struct {
	*sql.DB
}

const schema = `
CREATE VIRTUAL TABLE IF NOT EXISTS fts_dict USING fts5(
    expression,
    reading,
    reading_romaji,
    reading_romaji_alt,
    definitions,
    examples,
    pos,
    groups_json UNINDEXED,
    forms UNINDEXED,
    definition_tags,
    term_tags,
    sequence,
    score,
    tokenize=unicode61,
    prefix='2 3 4'
)`

func NewDB(dbPath string) (*DB, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}

	pragmas := []string{
		"PRAGMA journal_mode = WAL;",
		"PRAGMA busy_timeout = 10000;",
		"PRAGMA synchronous = NORMAL;",
		"PRAGMA cache_size = -64000;",
		"PRAGMA foreign_keys = ON;",
	}

	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			db.Close()
			return nil, err
		}
	}

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}

	return &DB{DB: db}, nil
}

func (d *DB) InsertFtsDictBatch(bank []FtsDict) error {
	tx, err := d.Begin()
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
        INSERT INTO fts_dict
        (expression, reading, reading_romaji, reading_romaji_alt, definitions, examples, pos, groups_json, forms, definition_tags, term_tags, sequence, score)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
    `)
	if err != nil {
		return fmt.Errorf("prepare: %w", err)
	}
	defer stmt.Close()

	for _, entry := range bank {
		// Definitions are joined with a space-bounded " | " (rather than
		// "\n\n") specifically so Search() can reliably detect an exact or
		// word-boundary gloss match with a plain LIKE - "\n\n"-joined text
		// has no space around glosses that start/end a line, which broke
		// boundary matching entirely.
		defsJoined := joinWith(entry.Definitions, " | ")
		examplesJoined := joinDefinitions(entry.Examples)
		posJoined := joinDefinitions(entry.Pos)
		formsJoined := joinDefinitions(entry.Forms)

		groupsJSON, err := json.Marshal(entry.Groups)
		if err != nil {
			return fmt.Errorf("marshal groups: %w", err)
		}

		_, err = stmt.Exec(
			entry.Expression,
			entry.Reading,
			entry.ReadingRomaji,
			entry.ReadingRomajiAlt,
			defsJoined,
			examplesJoined,
			posJoined,
			string(groupsJSON),
			formsJoined,
			entry.DefinitionTags,
			entry.TermTags,
			entry.Sequence,
			entry.Score,
		)
		if err != nil {
			return fmt.Errorf("insert: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return nil
}

func (d *DB) HasAtLeastOneEntry() (bool, error) {
	var has bool
	err := d.QueryRow("SELECT EXISTS (SELECT 1 FROM fts_dict)").Scan(&has)
	return has, err
}

func (d *DB) FindEntryByID(id int) (FtsDict, error) {
	const q = `
        SELECT rowid, expression, reading, reading_romaji, reading_romaji_alt, definitions, examples, pos, groups_json, forms,
               definition_tags, term_tags, score, sequence
        FROM fts_dict
        WHERE rowid = ?
    `

	var dict FtsDict
	var defs, examples, pos, groupsJSON, forms string

	err := d.QueryRow(q, id).Scan(
		&dict.RowID, &dict.Expression, &dict.Reading, &dict.ReadingRomaji, &dict.ReadingRomajiAlt,
		&defs, &examples, &pos, &groupsJSON, &forms,
		&dict.DefinitionTags, &dict.TermTags, &dict.Score, &dict.Sequence,
	)

	if err == nil {
		dict.Definitions = splitWith(defs, " | ")
		dict.Examples = splitDefinitions(examples)
		dict.Pos = splitDefinitions(pos)
		dict.Forms = splitDefinitions(forms)
		_ = json.Unmarshal([]byte(groupsJSON), &dict.Groups)
	}

	return dict, err
}

// ftsQuote escapes a raw string for use as a literal FTS5 phrase, so that
// characters with special meaning in FTS5 query syntax (e.g. '-', ':', '"')
// are not misinterpreted as query operators/column filters.
func ftsQuote(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// - kanji -> search in expression 'kana'+'*'
// - romaji (if latin and no -e flag) -> search 'input'+'*' in reading_romaji, max priority on equality
// - English (if latin + -e flag) -> search in definitions, how?
func (d *DB) Search(input string, limit int, isEnglish bool) ([]FtsDict, error) {
	originalInput := input
	query := input

	// Normalization
	// - hiragana/katakana -> convert to romaji
	if kana.IsHiragana(input) || kana.IsKatakana(input) {
		query = kana.KanaToRomaji(input)
	} else if kana.IsLatin(input) && !isEnglish {
		// - romaji
		query = kana.NormalizeRomaji(input)
	}

	var where, orderBy string
	var args []any

	switch {
	case kana.IsLatin(input) && isEnglish:
		// English search. Definitions are stored as individual glosses
		// joined with " | ", e.g. "existence | being | presence". Padding
		// the column with " | " on both ends before matching turns every
		// gloss boundary (start/middle/end) into the same "% | x | %"
		// shape, and replacing "|" with a space for the looser check
		// makes "run" also match inside a multi-word gloss like "to run".
		where = `definitions MATCH ?`
		orderBy = `
			CASE
				WHEN (' | ' || definitions || ' | ') LIKE ('% | ' || ? || ' | %')
				THEN 20000
				WHEN (' ' || replace(definitions, '|', ' ') || ' ') LIKE ('% ' || ? || ' %')
				THEN 10000
				ELSE 0
			END DESC,
			score DESC`
		args = []any{ftsQuote(query) + "*", query, query}

	default:
		// Japanese / Romaji search. reading_romaji_alt covers words where
		// は/へ/を are pronounced as particles (wa/e/o) rather than
		// literally (ha/he/wo), e.g. こんにちは = "konnichiwa".
		exprPrefix := ftsQuote(originalInput) + "*"
		romajiClean := strings.ReplaceAll(query, "-", "")
		romajiPrefix := ftsQuote(romajiClean) + "*"
		where = `expression MATCH ? OR reading_romaji MATCH ? OR reading_romaji_alt MATCH ?`
		orderBy = `score DESC,
		           CASE WHEN expression = ? THEN 4500
		                WHEN reading_romaji = ? OR reading_romaji_alt = ? THEN 4000
		                ELSE 0 END DESC,
		           bm25(fts_dict, 20, 3, 38, 20, 3, 1, 1, 0, 0, 1, 1, 1, 1) DESC`
		args = []any{exprPrefix, romajiPrefix, romajiPrefix, originalInput, query, query}
	}

	q := fmt.Sprintf(`
        SELECT rowid, expression, reading, reading_romaji, reading_romaji_alt, definitions, examples, pos, groups_json, forms,
               definition_tags, term_tags, score, sequence
        FROM fts_dict
        WHERE %s
        ORDER BY %s
        LIMIT ?`, where, orderBy)

	args = append(args, limit)

	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()

	return scanEntries(rows)
}

// FindExact returns entries whose expression or reading equals one of terms.
func (d *DB) FindExact(terms []string) ([]FtsDict, error) {
	want := map[string]bool{}
	var phrases []string
	for _, t := range terms {
		if want[t] || !strings.ContainsFunc(t, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			continue
		}
		want[t] = true
		phrases = append(phrases, ftsQuote(t))
	}
	if len(phrases) == 0 {
		return nil, nil
	}

	rows, err := d.Query(`
        SELECT rowid, expression, reading, reading_romaji, reading_romaji_alt, definitions, examples, pos, groups_json, forms,
               definition_tags, term_tags, score, sequence
        FROM fts_dict
        WHERE fts_dict MATCH ?`, "{expression reading} : ("+strings.Join(phrases, " OR ")+")")
	if err != nil {
		return nil, fmt.Errorf("query failed: %w", err)
	}
	defer rows.Close()

	all, err := scanEntries(rows)
	if err != nil {
		return nil, err
	}
	entries := all[:0]
	for _, e := range all {
		if want[e.Expression] || want[e.Reading] {
			entries = append(entries, e)
		}
	}
	return entries, nil
}

func scanEntries(rows *sql.Rows) ([]FtsDict, error) {
	var entries []FtsDict
	for rows.Next() {
		var dict FtsDict
		var defs, examples, posStr, groupsJSON, forms string

		if err := rows.Scan(
			&dict.RowID, &dict.Expression, &dict.Reading, &dict.ReadingRomaji, &dict.ReadingRomajiAlt,
			&defs, &examples, &posStr, &groupsJSON, &forms,
			&dict.DefinitionTags, &dict.TermTags, &dict.Score, &dict.Sequence,
		); err != nil {
			return nil, err
		}

		dict.Definitions = splitWith(defs, " | ")
		dict.Examples = splitDefinitions(examples)
		dict.Pos = splitDefinitions(posStr)
		dict.Forms = splitDefinitions(forms)
		_ = json.Unmarshal([]byte(groupsJSON), &dict.Groups)

		entries = append(entries, dict)
	}
	return entries, rows.Err()
}

func (d *DB) Close() error {
	return d.DB.Close()
}

func joinDefinitions(defs []string) string {
	if len(defs) == 0 {
		return ""
	}
	return strings.Join(defs, "\n\n")
}

func splitDefinitions(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n\n")
}

func joinWith(items []string, sep string) string {
	if len(items) == 0 {
		return ""
	}
	return strings.Join(items, sep)
}

func splitWith(s, sep string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, sep)
}
