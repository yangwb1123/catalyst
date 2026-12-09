package grantrequestsetcontract

import (
	"fmt"
	"math"

	kd "forgeos/forge-core/internal/kerneldecisioncontract"
)

var budgetLimits = kd.Budget{
	MaxCalls: 1_000_000_000, MaxCostUSDMicros: 1_000_000_000_000_000,
	MaxInputTokens: 1_000_000_000, MaxNetworkBytes: 1_073_741_824,
	MaxOutputBytes: 1_073_741_824, MaxOutputTokens: 1_000_000_000,
	TimeoutMS: 86_400_000,
}

func budgetAtOrBelow(left, right kd.Budget) bool {
	return left.MaxCalls <= right.MaxCalls &&
		left.MaxCostUSDMicros <= right.MaxCostUSDMicros &&
		left.MaxInputTokens <= right.MaxInputTokens &&
		left.MaxNetworkBytes <= right.MaxNetworkBytes &&
		left.MaxOutputBytes <= right.MaxOutputBytes &&
		left.MaxOutputTokens <= right.MaxOutputTokens && left.TimeoutMS <= right.TimeoutMS
}

func checkedBudgetSum(entries []Entry) (kd.Budget, error) {
	var result kd.Budget
	for index := range entries {
		var err error
		result, err = addBudget(result, entries[index].ProposalBoundGrantRequest.Budget)
		if err != nil {
			return kd.Budget{}, fmt.Errorf("aggregate budget entry %d: %w", index, err)
		}
	}
	if result.MaxCalls == 0 || result.TimeoutMS == 0 || !budgetAtOrBelow(result, budgetLimits) {
		return kd.Budget{}, fmt.Errorf("aggregate budget exceeds the frozen global ceiling")
	}
	return result, nil
}

func addBudget(left, right kd.Budget) (kd.Budget, error) {
	values := [][2]int64{{left.MaxCalls, right.MaxCalls}, {left.MaxCostUSDMicros, right.MaxCostUSDMicros},
		{left.MaxInputTokens, right.MaxInputTokens}, {left.MaxNetworkBytes, right.MaxNetworkBytes},
		{left.MaxOutputBytes, right.MaxOutputBytes}, {left.MaxOutputTokens, right.MaxOutputTokens},
		{left.TimeoutMS, right.TimeoutMS}}
	result := make([]int64, len(values))
	for index, pair := range values {
		if pair[0] < 0 || pair[1] < 0 || pair[0] > math.MaxInt64-pair[1] {
			return kd.Budget{}, fmt.Errorf("signed int64 addition overflow")
		}
		result[index] = pair[0] + pair[1]
	}
	return kd.Budget{MaxCalls: result[0], MaxCostUSDMicros: result[1],
		MaxInputTokens: result[2], MaxNetworkBytes: result[3], MaxOutputBytes: result[4],
		MaxOutputTokens: result[5], TimeoutMS: result[6]}, nil
}

func usageAtOrBelow(action map[string]any, budget kd.Budget) bool {
	usage, ok := action["usage"].(map[string]any)
	if !ok {
		return false
	}
	pairs := []struct {
		field   string
		ceiling int64
	}{
		{"call_count", budget.MaxCalls}, {"cost_usd_micros", budget.MaxCostUSDMicros},
		{"input_tokens", budget.MaxInputTokens}, {"network_bytes", budget.MaxNetworkBytes},
		{"output_bytes", budget.MaxOutputBytes}, {"output_tokens", budget.MaxOutputTokens},
		{"timeout_ms", budget.TimeoutMS},
	}
	for _, pair := range pairs {
		value, ok := usage[pair.field].(int64)
		if !ok || value > pair.ceiling {
			return false
		}
	}
	return true
}

func actionTimeout(action map[string]any) (int64, bool) {
	usage, ok := action["usage"].(map[string]any)
	if !ok {
		return 0, false
	}
	value, ok := usage["timeout_ms"].(int64)
	return value, ok
}
