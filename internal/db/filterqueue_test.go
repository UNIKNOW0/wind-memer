package db

import "testing"

func TestFilterQueueOnlyUntouched(t *testing.T) {
	d := openTestDB(t)
	fresh := seedFile(t, d, "/m/a.png", MediaImage, nil, 0)
	_ = seedFile(t, d, "/m/b.png", MediaImage, nil, 5) // rated
	name := "custom"
	_ = seedFile(t, d, "/m/c.png", MediaImage, &name, 0) // custom display name
	tagged := seedFile(t, d, "/m/d.png", MediaImage, nil, 0)
	if err := d.SetFileTags(tagged.ID, []string{"кот"}); err != nil {
		t.Fatal(err)
	}

	rows, err := d.FilterQueue(100)
	if err != nil {
		t.Fatalf("FilterQueue: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != fresh.ID {
		t.Fatalf("want only the untouched file %d, got %+v", fresh.ID, rows)
	}

	// The fresh file leaves the queue once it gets any of the three marks.
	if err := d.SetRating(fresh.ID, 4); err != nil {
		t.Fatal(err)
	}
	rows, err = d.FilterQueue(100)
	if err != nil {
		t.Fatalf("FilterQueue after rating: %v", err)
	}
	if len(rows) != 0 {
		t.Errorf("rated file must leave the queue, got %+v", rows)
	}
}
