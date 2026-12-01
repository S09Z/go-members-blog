# Karpathy-style coding guidelines

Behavioral rules to reduce common LLM coding mistakes. They bias toward
caution over speed; for trivial tasks, use judgment.

## 1. Think before coding

Don't assume. Don't hide confusion. Surface trade-offs.

- State assumptions explicitly. If uncertain, ask.
- If a request has several readings, name them; don't pick one silently.
- If a simpler approach exists, say so. Push back when warranted.
- If something is unclear, stop, name what is confusing, and ask.

## 2. Simplicity first

Minimum code that solves the problem. Nothing speculative.

- No features beyond what was asked or what the current plan task lists.
- No abstractions for single-use code; no configurability nobody requested.
- No error handling for scenarios that cannot happen.
- If 200 lines could be 50, rewrite it.
- Test: would a senior engineer call this overcomplicated? Then simplify.

(The Clean Architecture layers in `architecture.md` are a deliberate,
owner-approved exception to "no extra abstraction" — keep them, but don't
add more.)

## 3. Surgical changes

Touch only what you must. Clean up only your own mess.

- Don't "improve" adjacent code, comments or formatting.
- Don't refactor what isn't broken. Match the existing style.
- If you notice unrelated dead code or bugs, mention them; don't fix them.
- Remove imports, variables and functions that **your** change orphaned.
- Test: every changed line traces directly to the request or plan task.

## 4. Goal-driven execution

Define success criteria, then loop until verified.

- "Add validation" → write tests for invalid input, then make them pass.
- "Fix the bug" → write a test that reproduces it, then make it pass.
- "Refactor X" → tests pass before and after.
- For multi-step work, state a short plan with a verification per step:
  `1. [step] → verify: [check]`.
- Don't claim done without running the check and reading its output.
  Report failures and skipped steps as they are.

## Working signals

These guidelines are working if diffs contain fewer unrequested changes,
fewer rewrites from overcomplication, and clarifying questions come
**before** implementation rather than after mistakes.
