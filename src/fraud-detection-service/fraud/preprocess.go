package fraud

// The StandardScaler the model was trained with (fraud-detection/fraud_triton_model_repo/
// fraud_preprocessor/1/trade_input_scaler.pkl). Used only when this service scales the
// inputs itself instead of sending them to Triton's fraud_ensemble.
var (
	scalerMeans = Features{
		5.0575, 5.0436, 0.9005, 20.144885, 251.337038,
		5059.21595584, 11.5631, 2.9841, 0.5069,
	}
	scalerScales = Features{
		2.5848778984702547, 2.5933567128337742, 0.29933217334593354,
		20.391909516932813, 144.15715308588247, 6712.66162419428,
		6.9133362705715395, 1.9932504082528115, 0.49995238773307205,
	}
)

// Scale applies the training StandardScaler: (x - mean) / scale for each input.
func Scale(f Features) Features {
	var scaled Features
	for i := range f {
		scaled[i] = (f[i] - scalerMeans[i]) / scalerScales[i]
	}
	return scaled
}
