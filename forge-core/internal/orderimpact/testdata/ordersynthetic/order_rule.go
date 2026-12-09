// Package ordersynthetic is an isolated scenario fixture. Its transitions
// exercise evidence wiring, not the business rules of a deployed order system.
package ordersynthetic

type Status string

const Pending Status = "pending"
const Paid Status = "paid"
const Shipped Status = "shipped"

type Order struct {
	id      string
	status  Status
	version int64
}

func AllowsOrderTransition(current, requested Status) bool {
	switch current {
	case Pending:
		return requested == Paid
	case Paid:
		return requested == Shipped
	default:
		return false
	}
}
