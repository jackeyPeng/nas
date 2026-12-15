package platform

import "testing"

func TestNormalizeRequestedDedupesAndSorts(t *testing.T) {
	in := RequestedGrant{
		Storage:       []string{"/data/nas1/Media/", "/data/nas1/Media", "", "/data/nas1/Docs"},
		MQTTSubscribe: []string{"b/topic", "a/topic"},
		MQTTPublish:   []string{"out/z", "out/a"},
		Database:      "  ",
	}
	got := NormalizeRequested(in)
	if len(got.Storage) != 2 || got.Storage[0] != "/data/nas1/Docs" || got.Storage[1] != "/data/nas1/Media" {
		t.Fatalf("storage normalize: got %#v", got.Storage)
	}
	if got.MQTTSubscribe[0] != "a/topic" || got.MQTTPublish[1] != "out/z" {
		t.Fatalf("topic sort: got %#v %#v", got.MQTTSubscribe, got.MQTTPublish)
	}
	if got.Database != "" {
		t.Fatalf("database should be trimmed to empty, got %q", got.Database)
	}
}

func TestGrantDigestIsOrderIndependent(t *testing.T) {
	a := ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/A", "/data/nas1/B"}}}
	b := ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/B/", "/data/nas1/A"}}}
	if GrantDigest(a) != GrantDigest(b) {
		t.Fatalf("digest must be order independent: %s != %s", GrantDigest(a), GrantDigest(b))
	}
	c := ApprovedGrant{Requested: RequestedGrant{Storage: []string{"/data/nas1/A"}}}
	if GrantDigest(a) == GrantDigest(c) {
		t.Fatalf("digest must change when storage set changes")
	}
	if len(GrantDigest(a)) != 64 {
		t.Fatalf("digest must be 64 hex chars, got %d", len(GrantDigest(a)))
	}
}

func TestGrantDiffFlagsEscalation(t *testing.T) {
	prev := EffectiveGrant{Storage: []string{"/data/nas1/A"}, Port: 9000}
	next := EffectiveGrant{Storage: []string{"/data/nas1/A", "/data/nas1/B"}, Port: 9000}
	d := GrantDiff(prev, next)
	if !d.Escalated {
		t.Fatalf("new storage must escalate")
	}
	if len(d.AddedStorage) != 1 || d.AddedStorage[0] != "/data/nas1/B" {
		t.Fatalf("added storage: %#v", d.AddedStorage)
	}
	if GrantDiff(prev, prev).Escalated {
		t.Fatalf("identical grant must not escalate")
	}
}
