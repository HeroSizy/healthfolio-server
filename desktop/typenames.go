package desktop

import (
	"strings"
	"unicode"
)

// englishNames are the data types whose plain name is not just the identifier with
// spaces put in: "Active Energy", not "Active Energy Burned". Only what is shown changes;
// the identifiers in the database, the API and the MCP tools stay as HealthKit has them.
var englishNames = map[string]string{
	"StepCount": "Steps", "HeartRate": "Heart Rate", "RestingHeartRate": "Resting Heart Rate",
	"HeartRateVariabilitySDNN": "Heart Rate Variability", "WalkingHeartRateAverage": "Walking Heart Rate Average",
	"HeartRateRecoveryOneMinute": "Heart Rate Recovery",
	"ActiveEnergyBurned":         "Active Energy", "BasalEnergyBurned": "Resting Energy",
	"DistanceWalkingRunning": "Walking + Running Distance", "DistanceCycling": "Cycling Distance",
	"DistanceSwimming": "Swimming Distance", "FlightsClimbed": "Flights Climbed",
	"SleepAnalysis": "Sleep", "OxygenSaturation": "Blood Oxygen", "BodyMass": "Weight",
	"BodyMassIndex": "Body Mass Index", "BodyFatPercentage": "Body Fat", "LeanBodyMass": "Lean Body Mass",
	"Height": "Height", "RespiratoryRate": "Respiratory Rate", "BodyTemperature": "Body Temperature",
	"AppleExerciseTime": "Exercise Minutes", "AppleStandTime": "Stand Minutes", "AppleStandHour": "Stand Hours",
	"AppleMoveTime": "Move Minutes", "AppleSleepingWristTemperature": "Wrist Temperature (Sleeping)",
	"AppleWalkingSteadiness": "Walking Steadiness", "MindfulSession": "Mindful Minutes", "Workout": "Workouts",
	"VO2Max": "VO2 Max", "BloodPressureSystolic": "Blood Pressure (Systolic)",
	"BloodPressureDiastolic": "Blood Pressure (Diastolic)", "BloodPressure": "Blood Pressure",
	"BloodGlucose": "Blood Glucose", "DietaryEnergyConsumed": "Dietary Energy", "DietaryWater": "Water",
	"DietaryCaffeine": "Caffeine", "EnvironmentalAudioExposure": "Environmental Sound Levels",
	"HeadphoneAudioExposure": "Headphone Audio Levels", "TimeInDaylight": "Time in Daylight",
	"WalkingDoubleSupportPercentage": "Double Support Time", "WalkingAsymmetryPercentage": "Walking Asymmetry",
	"SixMinuteWalkTestDistance": "Six-Minute Walk", "HandwashingEvent": "Handwashing",
	"HighHeartRateEvent": "High Heart Rate Notifications", "LowHeartRateEvent": "Low Heart Rate Notifications",
	"IrregularHeartRhythmEvent": "Irregular Rhythm Notifications",
}

// englishType is a data type (without its HealthKit prefix) in plain English words: a
// name from englishNames, or the identifier with spaces between its words.
func englishType(p string) string {
	if n, ok := englishNames[p]; ok {
		return n
	}
	return splitWords(p)
}

// splitWords puts spaces into a CamelCase identifier: "WalkingStepLength" is "Walking Step
// Length", "DietaryVitaminB12" is "Dietary Vitamin B12", "UVExposure" is "UV Exposure".
// Text that already has spaces, or is not such an identifier, is returned as it is.
func splitWords(s string) string {
	if strings.ContainsAny(s, " _-./") {
		return s
	}
	r := []rune(s)
	var b strings.Builder
	for i, c := range r {
		if i > 0 && unicode.IsUpper(c) {
			prev := r[i-1]
			nextLower := i+1 < len(r) && unicode.IsLower(r[i+1])
			// a new word starts after a lower-case letter, and at the last capital of a
			// run of capitals when a lower-case letter follows (UV|Exposure)
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextLower) || (unicode.IsDigit(prev) && nextLower) {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(c)
	}
	return b.String()
}
