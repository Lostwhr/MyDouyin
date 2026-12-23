package core

import (
	"net/http"
	"testing"
)

// 懂片帝 has no write interaction endpoint: its 收藏/追剧 action is stored in
// this device's 本地收藏 so it shows in 收藏追剧 and reaches the companion.
func TestDongpianCollectStoresLocalBookmark(t *testing.T) {
	c := startCore(t, Config{})
	registerFakeDongpian(t, c, "http://127.0.0.1:1")

	var det Detail
	if st := call(t, c, "GET", "/api/v1/modes/dongpian/detail?id=av_fanren_s1", nil, &det); st != http.StatusOK {
		t.Fatalf("detail HTTP %d", st)
	}
	if !det.CanCollect || det.Collected {
		t.Fatalf("initial detail collect = can %v collected %v, want can and not collected", det.CanCollect, det.Collected)
	}

	var act PlayActions
	if st := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeDongpian, ID: "av_fanren_s1", Action: "collect", On: true}, &act); st != http.StatusOK || !act.CanCollect || !act.Collected {
		t.Fatalf("collect HTTP %d actions=%+v", st, act)
	}
	var cards []MediaCard
	if st := call(t, c, "GET", "/api/v1/hub/bookmarks", nil, &cards); st != http.StatusOK {
		t.Fatalf("bookmarks HTTP %d", st)
	}
	if len(cards) != 1 || cards[0].Source != ModeDongpian || cards[0].ID != "av_fanren_s1" || cards[0].Title != "凡人修仙传" || cards[0].Cover == "" {
		t.Fatalf("local bookmarks = %+v", cards)
	}
	if st := call(t, c, "GET", "/api/v1/modes/dongpian/detail?id=av_fanren_s1", nil, &det); st != http.StatusOK || !det.Collected {
		t.Fatalf("detail after collect HTTP %d collected=%v", st, det.Collected)
	}

	if st := call(t, c, "POST", "/api/v1/play/interact", Interaction{Source: ModeDongpian, ID: "av_fanren_s1", Action: "collect", On: false}, &act); st != http.StatusOK || act.Collected {
		t.Fatalf("uncollect HTTP %d actions=%+v", st, act)
	}
	if st := call(t, c, "GET", "/api/v1/hub/bookmarks", nil, &cards); st != http.StatusOK || len(cards) != 0 {
		t.Fatalf("bookmarks after uncollect HTTP %d cards=%+v", st, cards)
	}
}
