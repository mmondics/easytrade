package fraud

import (
	"testing"
	"time"

	"github.com/google/uuid"
)

// Account and instrument from the live cluster, with the IDs broker-service sent to
// Triton for them before scoring moved to this service.
var (
	jamesNorton = uuid.MustParse("b2e7414c-4475-44c6-a509-2b65d2ac8619")
	instrument1 = uuid.MustParse("c0000000-0000-4000-8000-000000000001")
)

func TestMapID_KnownGuids_MatchBrokerService(t *testing.T) {
	cases := map[uuid.UUID]float32{jamesNorton: 7, instrument1: 1}
	for id, want := range cases {
		if got := MapID(id); got != want {
			t.Errorf("MapID(%s) = %v, want %v", id, got, want)
		}
	}
}

func TestMapID_AnyGuid_StaysWithinTrainedRange(t *testing.T) {
	for i := 0; i < 1000; i++ {
		if got := MapID(uuid.New()); got < 1 || got > 9 {
			t.Fatalf("MapID returned %v, want 1..9", got)
		}
	}
}

func TestForTrade_BuyFromLiveCluster_MatchesBrokerServicePayload(t *testing.T) {
	// broker-service sent [7,1,1,2,149.99232,299.98465,16,2,1] for this buy.
	at := time.Date(2026, 12, 15, 16, 57, 1, 0, time.UTC) // a Tuesday
	got := ForTrade(jamesNorton, instrument1, 2, 149.99232, true, true, at)
	want := Features{7, 1, 1, 2, 149.99232, 299.98464, 16, 2, 1}
	if got != want {
		t.Errorf("ForTrade = %v, want %v", got, want)
	}
}

func TestForTrade_FailedSellInOtherZone_UsesUtcAndFlags(t *testing.T) {
	est := time.FixedZone("EST", -5*3600)
	at := time.Date(2026, 12, 19, 22, 30, 0, 0, est) // Saturday 22:30 EST = Sunday 03:30 UTC
	got := ForTrade(jamesNorton, instrument1, 1, 10, false, false, at)
	if [4]float32{got[Succeeded], got[HourOfDay], got[DayOfWeek], got[IsBuy]} != [4]float32{0, 3, 0, 0} {
		t.Errorf("ForTrade = %v, want succeeded 0, hour 3, day 0 (Sunday), isBuy 0", got)
	}
}
