package migrations

import (
	"testing"
	"testing/fstest"
)

func TestLoadMigrations(t *testing.T) {
	script := &fstest.MapFile{Data: []byte("SELECT 1;")}
	for name, source := range map[string]fstest.MapFS{
		"empty":        {},
		"gap":          {"000001_one.up.sql": script, "000003_three.up.sql": script},
		"duplicate":    {"000001_one.up.sql": script, "000001_two.up.sql": script},
		"unnamed":      {"000001_.up.sql": script},
		"empty script": {"000001_one.up.sql": &fstest.MapFile{}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := loadMigrations(source); err == nil {
				t.Fatal("expected invalid migration set to be rejected")
			}
		})
	}
	steps, err := loadMigrations(fstest.MapFS{
		"000002_two.up.sql": script, "000001_one.up.sql": script, "000002_two.down.sql": script,
	})
	if err != nil || len(steps) != 2 || steps[0].version != 1 || steps[1].version != 2 {
		t.Fatalf("unexpected migrations %v, error %v", steps, err)
	}
}
