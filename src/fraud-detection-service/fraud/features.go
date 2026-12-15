// Package fraud turns trade events into the fraud model's inputs and scores them on an
// NVIDIA Triton Inference Server.
package fraud

import (
	"time"

	"github.com/google/uuid"
)

// trainedIDCount is the number of distinct account and instrument IDs the model was
// trained on (integers 1 to 9).
const trainedIDCount = 9

// Features are the model's nine raw inputs, in the order it was trained on.
type Features [9]float32

// Index of each input in Features.
const (
	AccountID = iota
	InstrumentID
	Succeeded
	Quantity
	Price
	TotalValue
	HourOfDay
	DayOfWeek
	IsBuy
)

// ForTrade builds the model inputs for one trade. Hour and day of week are taken in UTC,
// with Sunday as day 0.
func ForTrade(accountID, instrumentID uuid.UUID, quantity, price float64, isBuy, succeeded bool, at time.Time) Features {
	utc := at.UTC()
	return Features{
		AccountID:    MapID(accountID),
		InstrumentID: MapID(instrumentID),
		Succeeded:    boolToFloat(succeeded),
		Quantity:     float32(quantity),
		Price:        float32(price),
		TotalValue:   float32(quantity * price),
		HourOfDay:    float32(utc.Hour()),
		DayOfWeek:    float32(utc.Weekday()),
		IsBuy:        boolToFloat(isBuy),
	}
}

// MapID maps a GUID to a stable number from 1 to 9. EasyTrade 2.0 identifies accounts and
// instruments by GUID, but the model was trained on integer IDs 1 to 9, so the same
// account or instrument always gets the same input within the range the model saw.
//
// The hash runs over the GUID's bytes in .NET's Guid.ToByteArray() order (the first
// three groups little-endian), so it gives the same numbers broker-service did when it
// called the model directly.
func MapID(id uuid.UUID) float32 {
	var hash int32 = 17
	for _, b := range dotnetByteOrder(id) {
		hash = hash*31 + int32(b)
	}
	return float32(uint32(hash)%trainedIDCount) + 1
}

func dotnetByteOrder(id uuid.UUID) [16]byte {
	var b [16]byte
	b[0], b[1], b[2], b[3] = id[3], id[2], id[1], id[0]
	b[4], b[5] = id[5], id[4]
	b[6], b[7] = id[7], id[6]
	copy(b[8:], id[8:])
	return b
}

func boolToFloat(v bool) float32 {
	if v {
		return 1
	}
	return 0
}
