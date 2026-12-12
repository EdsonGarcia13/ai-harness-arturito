# Implementation milestones

Each milestone ends with a runnable example, tests and a short demo in the README. Use a small pull request for each independently testable change.

| Stage | Deliverable | Evidence of completion |
| --- | --- | --- |
| 1 · Available | CLI and MCP server with a shared Go package | An integration test compares structured outputs and checks invalid inputs. |
| 2 · Next | Versioned evaluation set and keyword baseline | Publish expected evidence for lookup, multi-document and unanswerable questions. Report retrieval recall at 3, zero-result behavior and latency. |
| 3 | Hybrid retrieval | Compare keywords, embeddings and combined search over the same synthetic documents. Keep source IDs and document versions stable. |
| 4 | Cited answers and graph retrieval | Use dependency paths to gather original passages. Compare generated answers with and without graph expansion using a fixed model, prompt and evidence budget. |
| 5 | Controlled workflows | Add a simulated change request, explicit permissions, an approval record, redacted audit events and tests for denied requests. |
| 6 | Interview demo | Add a browser UI with evidence links, a graph view and measured comparisons. Provide an offline recording and review all materials before any public release. |

## First experiment

Create a synthetic test collection large enough to include plausible distractors. Keep development examples separate from held-out questions.

| Question | Expected evidence or behavior |
| --- | --- |
| Which key should a retry reuse? | R-02 |
| Does a $500.00 request need a second reviewer? | R-01 and the deterministic review output |
| Which team owns the service that records completed refunds? | R-03 and the ledger owner from the service catalog |
| Who approved refund 773? | Insufficient evidence. No approval history is available. |

Score retrieved evidence separately from generated answers. For answer quality, check factual correctness, citation support and correct abstention. Record per-query latency and cost. Report concrete failures even when aggregate scores improve. Keep the simplest retrieval strategy that meets the measured need.
