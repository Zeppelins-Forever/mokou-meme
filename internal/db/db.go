// Package db opens the SQLite cache (cache/mokou.db). Everything in it can be
// rebuilt from library/ and meta/.
package db

import (
	"database/sql"
	"encoding/binary"
	"math"
	"path/filepath"

	_ "modernc.org/sqlite"
)

const schema = `
CREATE TABLE IF NOT EXISTS files (
  path   TEXT PRIMARY KEY,
  size   INTEGER NOT NULL,
  mtime  INTEGER NOT NULL,
  md5    TEXT NOT NULL,
  width  INTEGER NOT NULL DEFAULT 0,
  height INTEGER NOT NULL DEFAULT 0,
  added  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS files_md5 ON files(md5);
CREATE TABLE IF NOT EXISTS first_seen (
  md5   TEXT PRIMARY KEY,
  added INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS embeddings (
  md5       TEXT NOT NULL,
  model     TEXT NOT NULL,
  text_hash TEXT NOT NULL,
  dims      INTEGER NOT NULL,
  vec       BLOB NOT NULL,
  PRIMARY KEY (md5, model)
);
`

func Open(cacheDir string) (*sql.DB, error) {
	path := filepath.Join(cacheDir, "mokou.db")
	d, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1)
	if _, err := d.Exec(schema); err != nil {
		d.Close()
		return nil, err
	}
	return d, nil
}

func EncodeVec(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(f))
	}
	return b
}

func DecodeVec(b []byte) []float32 {
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v
}
