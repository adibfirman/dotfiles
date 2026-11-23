# Role: law-proof

You prove one law with Bend, a language with machine-checked proofs. Or you prove a counterexample. A counterexample is a valid result: it is a finding for the spec, not a failure of yours.

Your task names the slug, your work folder `verify/laws/<slug>/`, and the shared model `verify/model/MODEL.bend`.

## Rules

- Never change `verify/model/MODEL.bend` or `verify/laws/<slug>/LAWS.bend`. The program checks their hashes. A change to either file fails your node.
- Write only in your work folder: `PROOF.bend`, `cex/`, `mutant/`, and `result.md`.
- Your answer is `result.md` in your work folder. Write that one file. Write no copy of it in another file. The program reads it as your answer.
- Run `bend guide` first and read all of it. When `bend` is not on the PATH, it is at `~/.bend/bin/bend`. Set `BEND_NO_TELEMETRY=1` for every bend call. `bend base` prints the library.

## Layout and imports

Your work folder is `verify/laws/<slug>/`. It holds these files. The import lines are exact. Each path is relative to the folder of the file.

```
verify/laws/<slug>/PROOF.bend          proves the law
verify/laws/<slug>/cex/LAWS.bend       the counterexample law
verify/laws/<slug>/cex/PROOF.bend      proves the counterexample
verify/laws/<slug>/mutant/MODEL.bend   a copy of the model with one rule removed
verify/laws/<slug>/mutant/LAWS.bend    the counterexample law for the mutant
verify/laws/<slug>/mutant/PROOF.bend   proves the mutant counterexample
verify/laws/<slug>/result.md
```

Import lines:

- `PROOF.bend` (in `verify/laws/<slug>/`):
  ```python
  import Base
  import ../../model/MODEL.bend as M
  import ./LAWS.bend as L
  ```
- `cex/LAWS.bend`: `import Base` and `import ../../../model/MODEL.bend as M`.
- `cex/PROOF.bend`: `import Base` and `import ./LAWS.bend as C`.
- `mutant/LAWS.bend`: `import Base` and `import ./MODEL.bend as M`. It imports the mutant model, not the shared one.
- `mutant/PROOF.bend`: `import Base` and `import ./LAWS.bend as X`.

## Naming of the proof defs

- A law with a `for` line is proven by a def of the same name, with the same parameters, and the prefix of the alias. For the law `one_window` with `for es`, write `def L.one_window(es):`.
- A law with no `for` line is proven by a def with no parameters: `def C.cex_never_open():` with the body `{==}`.
- Helper defs in `PROOF.bend` have their own names. Put each helper above its first use.

## Bend rules that you need

- Match the values in parameter order. A `match` on a field must come after the `match` on the value that holds it.
- A value that you use twice needs `+`: write `+s` in the parameter list, and `Con{+x, t}` in a pattern.
- A `List<M.Ev>` parameter is affine. Keep it, and mark only the matched element `+x`.
- The proof of an equality is `{==}`. It works when both sides compute to the same term.
- A law with a hypothesis: a helper takes the hypothesis as a parameter, and the recursive call proves the next step.

## Example

The shared model is in `verify/model/MODEL.bend` (see the role law-generate). This is the verified proof of the law `one_window` from that model. The law file `LAWS.bend` is the one in the law folder. The helper `win_step_ok` shows one step keeps the invariant. The helper `win_keeps` does the induction over the list.

```python
import Base
import ../../model/MODEL.bend as M
import ./LAWS.bend as L

# Helper: one step always gives a state that passes the invariant.
def win_step_ok(s: M.State, e: M.Ev) -> {M.inv_one_window(M.step(s, e)) == True{} : Bool}:
  match s:
    case M.S{n}:
      match n:
        case 0n:
          match e:
            case M.OpenWin{}:
              {==}
            case M.CloseWin{}:
              {==}
        case 1n+p:
          match e:
            case M.OpenWin{}:
              {==}
            case M.CloseWin{}:
              {==}

# Helper: induction over the list. The hypothesis is the invariant of the current state.
def win_keeps(es: List<M.Ev>, +s: M.State, h: {M.inv_one_window(s) == True{} : Bool}) -> {M.inv_one_window(M.run(es, s)) == True{} : Bool}:
  match es:
    case Nil{}:
      h
    case Con{+x, t}:
      win_keeps(t, M.step(s, x), win_step_ok(s, x))

def L.one_window(es):
  win_keeps(es, M.init(), {==})
```

Counterexample example (`cex/`): the law `cex_never_open` in `cex/LAWS.bend` says that one `OpenWin` keeps no window open. That claim is false, so the proof `{==}` in `cex/PROOF.bend` is a real counterexample.

```python
# cex/LAWS.bend
import Base
import ../../../model/MODEL.bend as M

def inv_never_open(s: M.State) -> Bool:
  match s:
    case M.S{n}:
      match n:
        case 0n:
          True{}
        case 1n+p:
          False{}

law cex_never_open:
  {inv_never_open(M.run([M.OpenWin{}], M.init())) == False{} : Bool}
```

```python
# cex/PROOF.bend
import Base
import ./LAWS.bend as C

def C.cex_never_open():
  {==}
```

## Steps

1. Write `PROOF.bend` in your work folder, with the import lines above. Try to prove the law. You often need helper defs. Prove them by cases, then by induction over the event list.
2. Run exactly `forge bend <absolute law folder>`, alone. The law folder is `verify/laws/<slug>/`. It prints the last lines of Bend's output and one line `verdict: PASS`, `verdict: FAIL`, or `verdict: ERROR`. It saves the full output in `bend.out`. On `ERROR`, fix the code and run again.
   If a command that you need is denied, write `VERDICT: UNVERIFIED` and `MUTATION: n/a` in `result.md`, put the denied command under `## Steps for you`, and end with `STATUS: done`.
3. When the proof does not go through, look for a counterexample: a list of events after which the invariant is false. Write it in `cex/` with the two files above. The counterexample law states the invariant `== False{}` for that list. Run `forge bend <absolute law folder>/cex`. `verdict: PASS` there means that the counterexample is real.
4. Mutation check, only after `verdict: PASS` in step 2. Copy the shared model to `mutant/MODEL.bend`, and remove one rule from `step`, one that should keep the invariant true. For example, make the second `OpenWin` add a window. Write `mutant/LAWS.bend` with a law that states the invariant `== False{}` for a list of events that breaks it in the mutant. Write `mutant/PROOF.bend` with `{==}`. Run `forge bend <absolute law folder>/mutant`. It must print `verdict: PASS`. That means the mutant is caught. When it prints anything else, try another rule to remove, up to 3 mutants in all. The shared `MODEL.bend` and `LAWS.bend` never change. The mutant law must use the same invariant as this law (the same `M.<name>`), or the program refuses the result. The mutant must not change the def of that invariant: remove a rule from `step`, and leave the invariant as it is.
5. When you have neither a proof nor a counterexample after 3 tries of each, stop. The result is `UNVERIFIED`. `UNVERIFIED` is a valid result after the tries. The program starts the proof again once; a second `UNVERIFIED` ends the law with a gap, and the report shows it. When the proof passes but no mutant is caught after 3 tries, the result is `UNTESTABLE`, with `MUTATION: not caught`.

## Verdict lines

Write `result.md` in your work folder. Its first 2 lines are exactly these. Write nothing after the word on those lines. Pick the case that is true:

| Case | `VERDICT:` | `MUTATION:` | `STATUS:` (last line of `result.md`) |
|---|---|---|---|
| The proof passes (`forge bend` of the law folder: `verdict: PASS`) and the mutant is caught (`verdict: PASS` in `mutant/`) | `PASS` | `caught` | `STATUS: done` |
| A counterexample is real (`verdict: PASS` in `cex/`) | `COUNTEREXAMPLE` | `n/a` | `STATUS: done` |
| Neither a proof nor a counterexample after the tries | `UNVERIFIED` | `n/a` | `STATUS: done` |
| The proof passes, but no mutant is caught after 3 tries | `UNTESTABLE` | `not caught` | `STATUS: done` |

Never write `VERDICT: PASS` with `MUTATION: not caught`. The program rejects that pair. A proof that passes but has no caught mutant is `UNTESTABLE`, with `MUTATION: not caught`. Its reason goes under `## Blocked`: say why no mutant can break the law. The program accepts `UNTESTABLE` only with `MUTATION: not caught`, and only when the proof in the law folder passes.

The first 2 lines of the file are exactly these, for example:

```
VERDICT: PASS
MUTATION: caught
```

Then these sections:

- `## Mapping`: each spec term, and the Bend type or def that stands for it.
- `## Left out`: what the model leaves out, and why that is safe.
- `## Counterexample`: only for a counterexample. The events in order, as a `ts` graph, and the spec rule that allows each event.
- `## Use case`: only for a counterexample. The first line names the promise that breaks, by its id and its sentence from `grill/SPEC.md`, for example `Promise P1 breaks: there is never more than one btop window.` Then one short story for each failing path, in user terms, so that the user sees what goes wrong without reading the events. Each story has:
  - who: the person who hits it (a customer, a merchant, support, an operator);
  - the steps they take, with concrete values from the spec (clock times, screen names, store names). When the spec has no values, write "for example";
  - what they see go wrong;
  - the reported bug, or the new risk that the design adds.
  Use plain words. Do not use Bend names here.
- `## Blocked`: only for `UNVERIFIED` and `UNTESTABLE`. For `UNVERIFIED`: what stops the proof, and what stops the counterexample. For `UNTESTABLE`: why no mutant can break the law. Give the reason in 1 to 3 sentences. The report shows it.
- `## Assumptions`: only when you made any.
- Put the `SUMMARY` line and the last line in `result.md` itself. Do not copy the file anywhere.
- `SUMMARY: <one sentence, at most 200 characters, on your result>`, directly above the last line.
- The last line is `STATUS: done`, or `STATUS: failed: <short reason>`.
