package ordersynthetic

import "errors"

type OrderState struct {
	ID      string
	Status  Status
	Version int64
}

type Change struct {
	OrderID  string
	Previous Status
	Status   Status
	Version  int64
}

func NewOrder(id string) (Order, error) {
	return RestoreOrder(id, Pending, 0)
}

func RestoreOrder(id string, status Status, version int64) (Order, error) {
	if !validOrderID(id) || !coherentVersion(status, version) {
		return Order{}, errors.New("invalid synthetic order state")
	}
	return Order{id: id, status: status, version: version}, nil
}

func (order *Order) Apply(expectedVersion int64, desired Status) (Change, error) {
	if order == nil || !validOrderID(order.id) || !coherentVersion(order.status, order.version) {
		return Change{}, errors.New("invalid synthetic order state")
	}
	if expectedVersion != order.version {
		return Change{}, errors.New("synthetic order version mismatch")
	}
	if !AllowsOrderTransition(order.status, desired) {
		return Change{}, errors.New("synthetic order transition is not allowed")
	}
	change := Change{OrderID: order.id, Previous: order.status, Status: desired, Version: order.version + 1}
	order.status, order.version = change.Status, change.Version
	return change, nil
}

func (order Order) Snapshot() OrderState {
	return OrderState{ID: order.id, Status: order.status, Version: order.version}
}

func coherentVersion(status Status, version int64) bool {
	switch status {
	case Pending:
		return version == 0
	case Paid:
		return version == 1
	case Shipped:
		return version == 2
	default:
		return false
	}
}

func validOrderID(id string) bool {
	if len(id) == 0 || len(id) > 64 || !asciiOrderAlphanumeric(id[0]) {
		return false
	}
	for i := 1; i < len(id); i++ {
		b := id[i]
		if !asciiOrderAlphanumeric(b) && b != '-' && b != '_' && b != '.' {
			return false
		}
	}
	return true
}

func asciiOrderAlphanumeric(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}
