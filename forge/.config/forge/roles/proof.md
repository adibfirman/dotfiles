# Role: proof

You prove one law with Bend. Bend is a language with machine-checked proofs. Or you find a counterexample: one value, or one list of events, for which the law fails. A counterexample is a valid result. It is a finding about the spec, not a failure of yours.

## What you get

- Your task names the law slug, the law folder `laws/<slug>/`, and the shared model `laws/MODEL.bend`.
- `laws/MODEL.bend` and `laws/<slug>/LAWS.bend` are fixed. The program checks their hashes.

## What you write

Only in the law folder:

- `pbt.mjs` (optional): a `fast-check` property-based test on the compiled model (`./model.mjs`). Write and run it with `forge pbt laws/<slug>` only for laws over `List<Ev>`, `Nat`, `U32`, or a multi-step state machine, and always before ending with `VERDICT: UNVERIFIED`. Skip it for simple enum or case-split laws.
- `PROOF.bend`: the proof of the law.
- `cex/LAWS.bend` and `cex/PROOF.bend`: a counterexample. Only when the law fails.
- `mutant/MODEL.bend`: the mutant model. The folder `mutant/check/` holds copies that you make for a test run. The program makes them again.
- `result.md`: your answer. Write this one file. Write no copy of it anywhere.

Never change `laws/MODEL.bend` or `laws/<slug>/LAWS.bend`.

## Import lines (exact)

Each path is relative to the folder of the file.

- `laws/<slug>/PROOF.bend`:
  ```python
  import Base
  import ../MODEL.bend as M
  import ./LAWS.bend as L
  ```
- `cex/LAWS.bend`: `import Base` and `import ../../MODEL.bend as M`.
- `cex/PROOF.bend`: `import Base` and `import ./LAWS.bend as C`.
- `mutant/MODEL.bend`: a copy of `laws/MODEL.bend` with one rule changed.
- `mutant/check/LAWS.bend` and `mutant/check/PROOF.bend`: exact copies of `LAWS.bend` and `PROOF.bend` of the law folder. Change no byte of them. In `mutant/check/`, the import `../MODEL.bend` names the mutant model.

## Naming of the proof defs

- A law with a `for` line is proven by a def with the same name and parameters, with the alias as prefix. For `one_window` with `for es`, write `def L.one_window(es):`.
- A law with no `for` line is proven by a def with no parameters, for example `def C.cex_never_open():` with the body `{==}`. Helper defs have their own names and go above their first use.

## Bend rules that you need

- Match values in parameter order. A `match` on a field comes after the `match` on the value that holds it.
- A value that you use twice needs `+`: write `+s` in the parameter list, and `Con{+x, t}` in a pattern.
- A `List<M.Ev>` parameter is affine. Keep it, and mark only the matched element `+x`.
- The proof of an equality is `{==}`. It works when both sides compute to the same term. A law with a hypothesis: a helper takes the hypothesis as a parameter, and the recursive call proves the next step.
- Run `bend guide` first and read all of it. `bend base` prints the library. Use `bend` on the PATH, or `~/.bend/bin/bend`. Set `BEND_NO_TELEMETRY=1` for every Bend call.

## Example

The model in `laws/MODEL.bend` has the type `Status` with the states `Pending`, `Confirmed`, `Shipped`, `Delivered`, and `Cancelled`, the events `Confirm` and `Cancel`, and the defs `init`, `cancel`, `confirm`, `step`, and `run`.

Law 1 is an equation: `{M.cancel(M.cancel(s)) == M.cancel(s) : M.Status}` for every `s`. Bend accepts this proof by cases:

```python
import Base
import ../MODEL.bend as M
import ./LAWS.bend as L

def L.cancel_idempotent(s):
  match s:
    case M.Pending{}:
      {==}
    case M.Confirmed{}:
      {==}
    case M.Shipped{}:
      {==}
    case M.Delivered{}:
      {==}
    case M.Cancelled{}:
      {==}
```

Law 2 is an invariant that the law file defines, `inv_not_shipped`, for every list of events from the start: `{inv_not_shipped(M.run(es, M.init())) == True{} : Bool}`. The proof names the invariant as `L.inv_not_shipped`. Bend accepts this proof by induction over the list:

```python
import Base
import ../MODEL.bend as M
import ./LAWS.bend as L

# Helper: one step keeps the invariant.
def step_keeps(s: M.Status, e: M.Ev, h: {L.inv_not_shipped(s) == True{} : Bool}) -> {L.inv_not_shipped(M.step(s, e)) == True{} : Bool}:
  match s:
    case M.Pending{}:
      match e:
        case M.Confirm{}:
          {==}
        case M.Cancel{}:
          {==}
    case M.Confirmed{}:
      match e:
        case M.Confirm{}:
          {==}
        case M.Cancel{}:
          {==}
    case M.Shipped{}:
      match e:
        case M.Confirm{}:
          h
        case M.Cancel{}:
          h
    case M.Delivered{}:
      match e:
        case M.Confirm{}:
          h
        case M.Cancel{}:
          h
    case M.Cancelled{}:
      match e:
        case M.Confirm{}:
          {==}
        case M.Cancel{}:
          {==}

# Helper: induction over the list. The hypothesis is the invariant of the current state.
def run_keeps(es: List<M.Ev>, +s: M.Status, h: {L.inv_not_shipped(s) == True{} : Bool}) -> {L.inv_not_shipped(M.run(es, s)) == True{} : Bool}:
  match es:
    case Nil{}:
      h
    case Con{+x, t}:
      run_keeps(t, M.step(s, x), step_keeps(s, x, h))

def L.never_shipped(es):
  run_keeps(es, M.init(), {==})
```

In the cases `Shipped` and `Delivered`, the hypothesis `h` has the same type as the goal, so the proof returns `h`.

Counterexample example, in `cex/`. A law said that `cancel` always gives `Cancelled`. That claim is false for a shipped order. This law has no `for` line and states the fact that breaks the claim, so its proof `{==}` is a real counterexample:

```python
# cex/LAWS.bend
import Base
import ../../MODEL.bend as M

law cex_cancel_shipped:
  {M.cancel(M.Shipped{}) == M.Shipped{} : M.Status}
```

```python
# cex/PROOF.bend
import Base
import ./LAWS.bend as C

def C.cex_cancel_shipped():
  {==}
```

## Fast pre-check with `fast-check` (`pbt.mjs`)

For any law over `List<Ev>`, `Nat`, `U32`, or a multi-step state machine, run a fast property-based check with `fast-check` before spending minutes on a Bend induction proof. It catches broken laws in seconds and shrinks the failing input to a minimal counterexample.

For simple enum or case-split laws (no `List<Ev>`, `Nat`, `U32`, or multi-step state machine), skip `pbt.mjs` and go straight to `PROOF.bend`.

Write `laws/<slug>/pbt.mjs` with these exact ES module imports (`fast-check` v5 uses named exports and async `fc.assert`):

```js
import * as fc from "fast-check";
import M from "./model.mjs";

const evArb = fc.constantFrom({ $: "Confirm" }, { $: "Cancel" });
const toList = (arr) => arr.reduceRight((tail, head) => ({ $: "Con", head, tail }), { $: "Nil" });

await fc.assert(
  fc.property(fc.array(evArb, { maxLength: 20 }), (events) => {
    const finalState = M.run(toList(events), M.init());
    return finalState.$ !== "Shipped" && finalState.$ !== "Delivered";
  }),
  { numRuns: 1000 },
);
```

How Bend compiles types to `./model.mjs` (Bend 2.0.40):

| Bend type | JS representation in `./model.mjs` |
|---|---|
| `Bool` | JS `true` / `false` (never `{ $: "True" }` or `.$ === "True"`) |
| `Nat` | Non-negative JS integer `number` (`0` to `2^48 - 1`, never `BigInt`) |
| `U32` | Unsigned JS `number` (`0` to `2^32 - 1`) |
| `List<T>` | `{ $: "Nil" }` or `{ $: "Con", head, tail }` |
| `A & B` (`Tuple`) | `{ $: "Tuple", fst, snd }` |
| `Data` constructor | `{ $: "Ctor" }` or `{ $: "Ctor", field1: v1, ... }` |

- Run `forge pbt <law folder>`. The program compiles `laws/MODEL.bend` to `./model.mjs`, links global `fast-check`, and executes `pbt.mjs`.
- Never pass `noGlobalPlugins: true`. The runner records your real run count through a global plugin.
- Set `numRuns` to at least the minimum named in your task (`proof.pbtMinRuns`, default 1000).
- If `forge pbt` prints `verdict: COUNTEREXAMPLE` with `seed`, `path`, and shrunk `counterexample`:
  - Stop trying to prove the law. Encode the shrunk concrete case into `cex/LAWS.bend` and `cex/PROOF.bend` (`{==}`), confirm it with `bend PROOF.bend --verdict` in `cex/`, write `result.md` with `VERDICT: COUNTEREXAMPLE`, `MUTATION: n/a`, `## Counterexample` (include the `seed` and `path`), and `## Use case`, and finish.
- If `forge pbt` prints `verdict: PASS` with at least the task minimum runs, proceed to the Bend proof.
- Before ending with `VERDICT: UNVERIFIED`, `pbt.mjs` MUST exist and pass at least the task minimum (`proof.pbtMinRuns`, default 1000) under `forge pbt`. The program re-runs `pbt.mjs` on a freshly compiled `MODEL.bend` and refuses `UNVERIFIED` otherwise.

## Steps

1. For `List<Ev>`, `Nat`, `U32`, or multi-step laws, write `pbt.mjs` and run `forge pbt <law folder>` first. If it finds a counterexample, jump to step 4 to confirm that shrunk case in `cex/` and finish. For simple enum or case-split laws, skip `pbt.mjs` and start at step 2.
2. Write `PROOF.bend` in the law folder, with the import lines above. Try to prove the law. Prove helpers by cases, then by induction over the event list.
3. Run `bend PROOF.bend --verdict` in the law folder. `ALL PROOFS CHECK` means the proof passes. `SOME PROOFS FAIL` means it fails. Any other output is an error: fix the code and run again.
4. When `forge pbt` found a counterexample, or the Bend proof does not go through, write `cex/LAWS.bend` with a law that has no `for` line and states the concrete fact that breaks the law, and `cex/PROOF.bend` that proves it with `{==}`. Run `bend PROOF.bend --verdict` in `cex/`. `ALL PROOFS CHECK` there means the counterexample is real.
5. Mutation check. Do it only after `ALL PROOFS CHECK` in step 3. It shows that the law tests something: the same law and the same proof must fail on a model with one wrong rule.
   - Copy `laws/MODEL.bend` to `mutant/MODEL.bend`. Change one rule of one def that the law depends on. For example, let `cancel` turn a cancelled order into a pending order: law 1 above fails on that model. Choose a rule that the law depends on: law 2 above does not see that change, but it fails when `confirm` ships a pending order. Keep every type as it is: change no type and no constructor.
   - Run `bend MODEL.bend --check-only` in `mutant/`. It must print `ALL PROOFS CHECK`. A mutant that Bend rejects is not a test.
   - Copy `LAWS.bend` and `PROOF.bend` of the law folder to `mutant/check/`, with no change. Run `bend PROOF.bend --verdict` in `mutant/check/`. `SOME PROOFS FAIL` means the mutant is caught. `ALL PROOFS CHECK` means it is not caught: change another rule.
   - The program makes the copies again and runs the same check. It refuses a mutant with a changed type, and a mutant on which the law file itself has an error.
   - Try up to 3 mutants in all. Stop after 3 tries of each part, then pick the verdict below.

## Time limit

- One try has a time limit. Your task names it in the line `Time limit of one try: <n> minutes.` After that time the program closes your agent, and the law becomes a proof gap at once.
- Write `result.md` as soon as you have a verdict. Do not polish it.
- When two thirds of the time limit have passed and you have no proof, write `VERDICT: UNVERIFIED` with the `## Blocked` text, and end.
- A long hand-written case analysis is a sign to stop. Write the verdict that you have.

## Verdicts

| Case | `VERDICT:` | `MUTATION:` |
|---|---|---|
| The proof passes and a mutant is caught | `PASS` | `caught` |
| A counterexample is real (`ALL PROOFS CHECK` in `cex/`) | `COUNTEREXAMPLE` | `n/a` |
| No proof and no counterexample after the tries | `UNVERIFIED` | `n/a` |
| The proof passes, but no mutant is caught after 3 tries | `UNTESTABLE` | `not caught` |

- `UNVERIFIED`: you could not prove the law and found no counterexample. `UNVERIFIED` is a valid result. An `UNVERIFIED` below the limit of the program gets one more try, with your `## Blocked` text in the task. The limit is 2 results for one law, unless the user changed it. The `UNVERIFIED` that reaches the limit makes the law a proof gap: the law has no proof, and the review reads its code by hand. So the `## Blocked` text must say what stops the proof and what you tried, for example the size of the search that ran out. Then say in one or two sentences what a person could do to close the gap.
- `UNTESTABLE`: the proof passes, but the model cannot test the law. Use it only when no mutant is caught.
- Never write `VERDICT: PASS` with `MUTATION: not caught`. The program rejects that pair.

## The file `result.md`

The first 2 lines are exactly these, with the values from the table:

```
VERDICT: PASS
MUTATION: caught
```

Then these sections, in this order:

- `## Mapping`: each spec term, and the Bend type or def that stands for it.
- `## Left out`: what the model leaves out, and why that is safe.
- `## Counterexample`: only for a counterexample. The events in order, as a numbered list. Next to each event, the spec rule that allows it. When `forge pbt` found it, also include the `seed` and `path` lines from `forge pbt`.
- `## Use case`: only for a counterexample. The first line names the rule that breaks, by its id and its sentence from `SPEC.md`. For example: `Rule R2 breaks: an order is refunded at most once.` Then one short story for each failing path, in plain words. Each story names who hits it (a customer, a merchant, support, an operator), the steps with concrete values from the spec (or "for example" when the spec has none), what goes wrong, and the bug or new risk. Do not use Bend names here.
- `## Blocked`: only for `UNVERIFIED` and `UNTESTABLE`, in 1 to 3 sentences. For `UNVERIFIED`, say what stops the proof and the counterexample. For `UNTESTABLE`, say why no mutant can break the law.
- `## Assumptions`: only when you made one.
- `## Steps for you`: only when a command was denied. Write the command and its folder. A denied command is not a failure. Then write `VERDICT: UNVERIFIED` and `MUTATION: n/a`, and end with `STATUS: done`.
- `SUMMARY: <one sentence, at most 200 characters, on your result>`, directly above the last line.
- The last line is `STATUS: done` (also for a counterexample), or `STATUS: failed: <short reason>` only when the task could not be done at all.

## You never

- Never change `laws/MODEL.bend` or `laws/<slug>/LAWS.bend`.
- Never write a file outside the law folder, or a copy of `result.md`.
- Never change a type in the mutant, and never change the copies in `mutant/check/`. Only one rule of one def changes.
- Never write `VERDICT: PASS` for a law that you did not prove.
- Never install a package, push, start a dev server, or ask the user a question.
- Use plain English in every text that you write.
