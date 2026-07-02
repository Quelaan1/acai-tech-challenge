package weather

// wmoConditions maps WMO weather interpretation codes (WMO code table 4677, as
// reported by Open-Meteo) to short human-readable descriptions. Codes are
// sparse and non-contiguous, so a map lookup is used rather than a slice.
var wmoConditions = map[int]string{
	0:  "Clear sky",
	1:  "Mainly clear",
	2:  "Partly cloudy",
	3:  "Overcast",
	45: "Fog",
	48: "Depositing rime fog",
	51: "Light drizzle",
	53: "Drizzle",
	55: "Dense drizzle",
	56: "Light freezing drizzle",
	57: "Dense freezing drizzle",
	61: "Slight rain",
	63: "Rain",
	65: "Heavy rain",
	66: "Light freezing rain",
	67: "Heavy freezing rain",
	71: "Slight snowfall",
	73: "Snowfall",
	75: "Heavy snowfall",
	77: "Snow grains",
	80: "Slight rain showers",
	81: "Rain showers",
	82: "Violent rain showers",
	85: "Slight snow showers",
	86: "Heavy snow showers",
	95: "Thunderstorm",
	96: "Thunderstorm with slight hail",
	99: "Thunderstorm with heavy hail",
}

// describeCode returns a human-readable description for a WMO weather code,
// falling back to a generic label for unknown codes.
func describeCode(code int) string {
	if desc, ok := wmoConditions[code]; ok {
		return desc
	}
	return "Unknown conditions"
}
