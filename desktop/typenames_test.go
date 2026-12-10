package desktop

import "testing"

func TestTypeLabel(t *testing.T) {
	en, zh := &App{}, &App{zh: true}
	for id, want := range map[string]string{
		"HKQuantityTypeIdentifierActiveEnergyBurned": "Active Energy",
		"HKQuantityTypeIdentifierStepCount":          "Steps",
		"HKCategoryTypeIdentifierSleepAnalysis":      "Sleep",
		"HKWorkoutTypeIdentifier":                    "Workouts",
		"HKQuantityTypeIdentifierVO2Max":             "VO2 Max",
		// not in the table: the identifier's own words
		"HKQuantityTypeIdentifierWalkingStepLength":   "Walking Step Length",
		"HKQuantityTypeIdentifierDietaryVitaminB12":   "Dietary Vitamin B12",
		"HKQuantityTypeIdentifierUVExposure":          "UV Exposure",
		"HKQuantityTypeIdentifierNumberOfTimesFallen": "Number Of Times Fallen",
		// not a HealthKit identifier: left alone
		"my_custom.type": "my_custom.type",
		"Already Plain":  "Already Plain",
		"":               "",
	} {
		if got := en.typeLabel(id); got != want {
			t.Errorf("en %q: got %q, want %q", id, got, want)
		}
	}
	if got := zh.typeLabel("HKQuantityTypeIdentifierActiveEnergyBurned"); got != "活动能量" {
		t.Errorf("zh: got %q", got)
	}
	// Chinese has no name for it: plain English words rather than the identifier
	if got := zh.typeLabel("HKQuantityTypeIdentifierWalkingStepLength"); got != "Walking Step Length" {
		t.Errorf("zh fallback: got %q", got)
	}
}
