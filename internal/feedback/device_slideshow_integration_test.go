package feedback

import (
	"context"
	"testing"
)

func TestDeviceSlideshowPersistenceIntegration(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	applyTestMigration(t, pool, "000005_device_slideshows.up.sql")
	slug, err := store.GetDeviceSlideshow(ctx, "one")
	if err != nil || slug != "" {
		t.Fatal(slug, err)
	}
	for id, slug := range map[string]string{"one": "video", "two": "reception"} {
		if err := store.SetDeviceSlideshow(ctx, id, slug); err != nil {
			t.Fatal(err)
		}
	}
	recreated := NewStore(pool)
	if err := recreated.SetDeviceSlideshow(ctx, "one", "offers"); err != nil {
		t.Fatal(err)
	}
	saved, err := recreated.ListDeviceSlideshows(ctx)
	if err != nil || saved["one"] != "offers" || saved["two"] != "reception" {
		t.Fatal(saved, err)
	}
	if err := recreated.SetDeviceSlideshow(ctx, "one", ""); err != nil {
		t.Fatal(err)
	}
	saved, err = recreated.ListDeviceSlideshows(ctx)
	if err != nil || len(saved) != 1 || saved["two"] != "reception" {
		t.Fatal(saved, err)
	}
	if _, err := pool.Exec(ctx, "INSERT INTO device_slideshows VALUES ('unsafe','../admin',NOW())"); err == nil {
		t.Fatal("invalid slug accepted")
	}
	applyTestMigration(t, pool, "000005_device_slideshows.down.sql")
	applyTestMigration(t, pool, "000005_device_slideshows.up.sql")
}
