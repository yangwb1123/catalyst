package golexicalhttp

const unprovenMethodPartition = "request_method_partition_not_proven"

type methodPartitionGap struct {
	ReasonCode   string            `json:"reason_code"`
	Registration routeRegistration `json:"registration"`
}

type muxRegistrationKey struct {
	constructor Symbol
	pattern     string
}

func collectMethodPartitionGaps(registrations []routeRegistration, routes []Route) []methodPartitionGap {
	projected := make(map[muxRegistrationKey]bool, len(routes))
	for _, route := range routes {
		projected[muxRegistrationKey{route.Constructor, route.MuxPattern}] = true
	}
	gaps := make([]methodPartitionGap, 0)
	for _, registration := range registrations {
		if !projected[muxRegistrationKey{registration.Constructor, registration.MuxPattern}] {
			gaps = append(gaps, methodPartitionGap{
				Registration: registration, ReasonCode: unprovenMethodPartition,
			})
		}
	}
	return gaps
}

func (gap methodPartitionGap) matches(selection Query) bool {
	return selection.ConstructorPackage == gap.Registration.Constructor.PackagePath &&
		selection.ConstructorName == gap.Registration.Constructor.Name &&
		selection.MuxPattern == gap.Registration.MuxPattern
}
