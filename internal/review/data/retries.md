# R-02 · Safe retries

The refunds service must send an idempotency key to payments. Reuse the same key when retrying a failed request. Test that retrying the same refund produces only one ledger entry.
