package database

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	. "github.com/smartystreets/goconvey/convey"
)

func field(name string, oid uint32) pgconn.FieldDescription {
	return pgconn.FieldDescription{Name: name, DataTypeOID: oid}
}

func Test_Row(t *testing.T) {
	Convey("Given values of various PostgreSQL types", t, func() {
		ts := time.Date(2024, 3, 1, 10, 30, 0, 0, time.UTC)

		row := newRow(
			[]pgconn.FieldDescription{
				field("z", pgtype.Int4OID),
				field("a", pgtype.TextOID),
				field("date", pgtype.DateOID),
				field("ts", pgtype.TimestampOID),
				field("tstz", pgtype.TimestamptzOID),
				field("id", pgtype.UUIDOID),
				field("doc", pgtype.JSONBOID),
				field("nan", pgtype.Float8OID),
				field("span", pgtype.IntervalOID),
				field("tags", pgtype.TextArrayOID),
				field("missing", pgtype.TextOID),
			},
			[]any{
				int32(7), "x", ts, ts, ts,
				[16]byte{0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0, 0x12, 0x34, 0x56, 0x78, 0x9a, 0xbc, 0xde, 0xf0},
				map[string]any{"ignored": true}, math.NaN(), pgtype.Interval{Days: 1, Valid: true},
				[]any{"a", "b"}, nil,
			},
			[][]byte{
				[]byte("7"), []byte("x"), nil, nil, nil, nil,
				[]byte(`{"big": 12345678901234567890}`), []byte("NaN"), []byte("1 day"), nil, nil,
			},
		)

		encoded, err := json.Marshal(row)
		So(err, ShouldBeNil)

		Convey("Keys keep column order and values are JSON-friendly", func() {
			So(string(encoded), ShouldEqual, `{"z":7,"a":"x","date":"2024-03-01","ts":"2024-03-01T10:30:00",`+
				`"tstz":"2024-03-01T10:30:00Z","id":"12345678-9abc-def0-1234-56789abcdef0",`+
				`"doc":{"big":12345678901234567890},"nan":"NaN","span":"1 day","tags":["a","b"],"missing":null}`)
		})
	})

	Convey("Given a repeated column label", t, func() {
		row := newRow(
			[]pgconn.FieldDescription{field("a", pgtype.Int4OID), field("b", pgtype.Int4OID), field("a", pgtype.Int4OID)},
			[]any{int32(1), int32(2), int32(3)},
			[][]byte{nil, nil, nil},
		)

		encoded, err := json.Marshal(row)
		So(err, ShouldBeNil)

		Convey("The first position is kept with the last value", func() {
			So(string(encoded), ShouldEqual, `{"a":3,"b":2}`)
		})
	})
}
