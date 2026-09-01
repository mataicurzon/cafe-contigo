package domain

type LedgerReason string

const (
	LedgerReasonChallengeReward LedgerReason = "CHALLENGE_REWARD"
	LedgerReasonOrderSpend      LedgerReason = "ORDER_SPEND"
	LedgerReasonAdminAdjustment LedgerReason = "ADMIN_ADJUSTMENT"
	LedgerReasonOrderRefund     LedgerReason = "ORDER_REFUND"
)
