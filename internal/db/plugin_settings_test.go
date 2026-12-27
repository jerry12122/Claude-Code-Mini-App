package db

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func TestPluginEnabledPersists(t *testing.T) {
	path := t.TempDir() + "/plugins.db"
	database, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	expect := func(want map[string]bool) {
		t.Helper()
		got, err := database.EnabledPlugins()
		if err != nil || len(got) != len(want) || (len(want) > 0 && !reflect.DeepEqual(got, want)) {
			t.Fatalf("got=%v err=%v，應為 %v", got, err, want)
		}
	}
	expect(nil) // 沒存過＝全部關閉

	var wg sync.WaitGroup
	want := map[string]bool{}
	for i := range 8 {
		name := fmt.Sprintf("p%d", i)
		want[name] = true
		wg.Go(func() {
			if err := database.SetPluginEnabled(name, true); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		})
	}
	wg.Wait()
	expect(want) // 同時更新不會互相蓋掉

	if err := database.SetPluginEnabled("p0", false); err != nil {
		t.Fatal(err)
	}
	delete(want, "p0")
	database.Close()
	if database, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	expect(want)

	if _, err := database.Exec(`UPDATE settings SET value = 'broken' WHERE key = 'plugins'`); err != nil {
		t.Fatal(err)
	}
	expect(nil) // 內容損壞時當成全部關閉
}
