package sqlitemigrationlexical

import (
	"fmt"
	"maps"
	"slices"
)

type deltaIndexWitness struct {
	Columns    []indexColumn    `json:"columns"`
	Resolution string           `json:"resolution"`
	Source     deltaByteWitness `json:"source"`
	Table      string           `json:"table"`
	Unique     bool             `json:"unique"`
}

type deltaVersionWitness struct {
	Source     deltaByteWitness `json:"source"`
	Value      int64            `json:"value"`
	ValueRange declarationRange `json:"value_range"`
}

func compareDeltaIndexes(before, after *lexicalFacts) ([]deltaRow[deltaIndexWitness], []deltaRow[deltaVersionWitness], error) {
	if before == nil || after == nil {
		return nil, nil, fmt.Errorf("SQLite index comparison requires both recognized selections")
	}
	old, err := deltaIndexesByName(before)
	if err != nil {
		return nil, nil, err
	}
	next, err := deltaIndexesByName(after)
	if err != nil {
		return nil, nil, err
	}
	versions, err := compareDeltaVersions(before, after)
	if err != nil {
		return nil, nil, err
	}
	keys := make([]string, 0, len(old)+len(next))
	keys = slices.AppendSeq(keys, maps.Keys(old))
	keys = slices.AppendSeq(keys, maps.Keys(next))
	slices.Sort(keys)
	indexes := make([]deltaRow[deltaIndexWitness], 0)
	for _, name := range slices.Compact(keys) {
		b, bPresent := old[name]
		a, aPresent := next[name]
		row := deltaRow[deltaIndexWitness]{Name: name, ChangedFields: []string{}}
		switch {
		case !bPresent:
			row.Candidate, row.Status = &a, deltaCandidateOnly
		case !aPresent:
			row.Baseline, row.Status = &b, deltaBaselineOnly
		default:
			row.ChangedFields = deltaIndexFields(b, a)
			if len(row.ChangedFields) == 0 {
				continue
			}
			row.Baseline, row.Candidate, row.Status = &b, &a, deltaChanged
		}
		indexes = append(indexes, row)
	}
	return indexes, versions, nil
}

func deltaIndexesByName(facts *lexicalFacts) (map[string]deltaIndexWitness, error) {
	indexes := make(map[string]deltaIndexWitness, len(facts.declarations.Indexes))
	for _, index := range facts.declarations.Indexes {
		if _, exists := indexes[index.Name]; exists || !bareDeclarationName(sqlToken{kind: wordToken, text: index.Name}) {
			return nil, fmt.Errorf("invalid or duplicate recognized SQLite index name")
		}
		span, err := makeDeltaByteWitness(facts.raw, index.SourceRange)
		if err != nil {
			return nil, err
		}
		indexes[index.Name] = deltaIndexWitness{
			Columns: slices.Clone(index.Columns), Resolution: index.Resolution, Source: span,
			Table: index.Table, Unique: index.Unique,
		}
	}
	return indexes, nil
}

func deltaIndexFields(before, after deltaIndexWitness) []string {
	changed := make([]string, 0, 5)
	sameColumns := slices.EqualFunc(before.Columns, after.Columns, func(a, b indexColumn) bool {
		return a.Name == b.Name && a.Direction == b.Direction
	})
	if !sameColumns {
		changed = append(changed, "columns")
	}
	if before.Resolution != after.Resolution {
		changed = append(changed, "resolution")
	}
	if before.Source.ContentSHA256 != after.Source.ContentSHA256 {
		changed = append(changed, "source_bytes")
	}
	if before.Table != after.Table {
		changed = append(changed, "table")
	}
	if before.Unique != after.Unique {
		changed = append(changed, "unique")
	}
	return changed
}

func compareDeltaVersions(before, after *lexicalFacts) ([]deltaRow[deltaVersionWitness], error) {
	b, err := selectedDeltaVersion(before)
	if err != nil {
		return nil, err
	}
	a, err := selectedDeltaVersion(after)
	if err != nil {
		return nil, err
	}
	result := make([]deltaRow[deltaVersionWitness], 0, 1)
	row := deltaRow[deltaVersionWitness]{Baseline: b, Candidate: a, Name: "user_version", ChangedFields: []string{}}
	switch {
	case b == nil && a == nil:
		return result, nil
	case b == nil:
		row.Status = deltaCandidateOnly
	case a == nil:
		row.Status = deltaBaselineOnly
	default:
		if b.Source.ContentSHA256 != a.Source.ContentSHA256 {
			row.ChangedFields = append(row.ChangedFields, "source_bytes")
		}
		if b.Value != a.Value {
			row.ChangedFields = append(row.ChangedFields, "value")
		}
		if len(row.ChangedFields) == 0 {
			return result, nil
		}
		row.Status = deltaChanged
	}
	return append(result, row), nil
}

func selectedDeltaVersion(facts *lexicalFacts) (*deltaVersionWitness, error) {
	switch len(facts.declarations.Pragmas) {
	case 0:
		return nil, nil
	case 1:
		row := facts.declarations.Pragmas[0]
		span, err := makeDeltaByteWitness(facts.raw, row.SourceRange)
		if err != nil {
			return nil, err
		}
		return &deltaVersionWitness{Source: span, Value: row.Value, ValueRange: row.ValueRange}, nil
	default:
		return nil, fmt.Errorf("ambiguous recognized SQLite user_version assignments")
	}
}
