package database

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// Row is one result row that marshals to a JSON object with keys in column order, so a
// `SELECT b, a` comes back as {"b":..,"a":..} rather than alphabetically sorted. A repeated column
// label keeps its first position and takes the last value.
type Row struct {
	columns []string
	values  []any
}

func (r *Row) set(column string, value any) {
	for i, existing := range r.columns {
		if existing == column {
			r.values[i] = value

			return
		}
	}

	r.columns = append(r.columns, column)
	r.values = append(r.values, value)
}

// Get returns the value of column, for tests and callers that need a single field.
func (r *Row) Get(column string) (any, bool) {
	for i, existing := range r.columns {
		if existing == column {
			return r.values[i], true
		}
	}

	return nil, false
}

func (r Row) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer

	buf.WriteByte('{')

	for i, column := range r.columns {
		if i > 0 {
			buf.WriteByte(',')
		}

		key, err := json.Marshal(column)
		if err != nil {
			return nil, err
		}

		value, err := json.Marshal(r.values[i])
		if err != nil {
			return nil, fmt.Errorf("column %q: %w", column, err)
		}

		buf.Write(key)
		buf.WriteByte(':')
		buf.Write(value)
	}

	buf.WriteByte('}')

	return buf.Bytes(), nil
}

// newRow converts decoded pgx values into JSON-friendly ones. Numbers, booleans, strings, json and
// arrays keep their JSON shape; timestamps become ISO-8601 strings; any other PostgreSQL type
// (interval, time, inet, geometric types, ...) is returned as its PostgreSQL text representation.
// rawValues must be the text-format column values (the query runs over the simple protocol).
func newRow(fields []pgconn.FieldDescription, values []any, rawValues [][]byte) Row {
	row := Row{
		columns: make([]string, 0, len(fields)),
		values:  make([]any, 0, len(fields)),
	}

	for i, field := range fields {
		var value any

		switch {
		case values[i] == nil:
			value = nil
		case field.DataTypeOID == pgtype.JSONOID || field.DataTypeOID == pgtype.JSONBOID:
			value = jsonValue(rawValues[i])
		default:
			normalized, ok := normalize(values[i], timeKindOf(field.DataTypeOID))
			if ok {
				value = normalized
			} else {
				value = string(rawValues[i])
			}
		}

		row.set(field.Name, value)
	}

	return row
}

type timeKind int

const (
	timeKindTimestamptz timeKind = iota
	timeKindTimestamp
	timeKindDate
)

func timeKindOf(oid uint32) timeKind {
	switch oid {
	case pgtype.DateOID, pgtype.DateArrayOID:
		return timeKindDate
	case pgtype.TimestampOID, pgtype.TimestampArrayOID:
		return timeKindTimestamp
	default:
		return timeKindTimestamptz
	}
}

// normalize returns a value json.Marshal encodes faithfully, or false when the caller should fall
// back to the text representation.
func normalize(value any, kind timeKind) (any, bool) {
	switch v := value.(type) {
	case nil, bool, string, []byte,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64:
		return v, true
	case float32:
		return normalizeFloat(float64(v))
	case float64:
		return normalizeFloat(v)
	case pgtype.Numeric:
		// Marshals as an exact JSON number, or "NaN"/"Infinity" strings.
		return v, true
	case time.Time:
		return formatTime(v, kind), true
	case [16]byte:
		return formatUUID(v), true
	case []any:
		normalized := make([]any, len(v))

		for i, element := range v {
			n, ok := normalize(element, kind)
			if !ok {
				return nil, false
			}

			normalized[i] = n
		}

		return normalized, true
	default:
		return nil, false
	}
}

func normalizeFloat(value float64) (any, bool) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		// JSON has no NaN/Infinity; fall back to PostgreSQL's text form.
		return nil, false
	}

	return value, true
}

func formatTime(value time.Time, kind timeKind) string {
	switch kind {
	case timeKindDate:
		return value.Format(time.DateOnly)
	case timeKindTimestamp:
		return value.Format("2006-01-02T15:04:05.999999")
	default:
		return value.UTC().Format(time.RFC3339Nano)
	}
}

func formatUUID(value [16]byte) string {
	return fmt.Sprintf("%x-%x-%x-%x-%x", value[0:4], value[4:6], value[6:8], value[8:10], value[10:16])
}

func jsonValue(raw []byte) any {
	if json.Valid(raw) {
		return json.RawMessage(bytes.Clone(raw))
	}

	return string(raw)
}
