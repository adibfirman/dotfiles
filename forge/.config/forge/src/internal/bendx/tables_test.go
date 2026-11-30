package bendx

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// tableModel is a model with an enum type, a record type, and defs with each kind of parameter.
const tableModel = `import Base

# The status of an order.
type Status is Data:
  Pending{}
  Paid{}
  Cancelled{}

type Order is Data:
  Order{status: Status, total: Nat}

def cancel(s: Status) -> Status:
  match s:
    case Pending{}:
      Cancelled{}
    case Paid{}:
      Paid{}
    case Cancelled{}:
      Cancelled{}

def pick(b: Bool, s: Status) -> Status:
  match b:
    case True{}:
      s
    case False{}:
      Pending{}

def add_fee(total: Nat) -> Nat:
  (total + 5n : Nat)

def pay(o: Order) -> Order:
  match o:
    case Order{status, total}:
      Order{Paid{}, total}

def count(xs: List<Status>) -> Nat:
  match xs:
    case Nil{}:
      0n
    case Con{h, t}:
      1n+count(t)
`

// sigText has first lines that need care: a function type, a def with no result type, and marks on a parameter.
const sigText = "def twice(~f: U32 -> U32, x: U32) -> U32:\n  f(f(x))\n\ndef fill(x, y):\n  x\n\ndef keep(+s: Status, n: Nat) -> Status & Nat:  # a comment\n  (s, n)\n"

// sigByName returns the first line of one def of a text.
func sigByName(t *testing.T, text, name string) Sig {
	t.Helper()
	for _, s := range Sigs(text) {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no first line for the def %s", name)
	return Sig{}
}

// TestSigs checks the names, the parameters, and the result types of the first lines of the defs.
func TestSigs(t *testing.T) {
	var names []string
	for _, s := range Sigs(tableModel) {
		names = append(names, s.Name)
	}
	if got := strings.Join(names, ","); got != "cancel,pick,add_fee,pay,count" {
		t.Fatalf("defs = %s, want cancel,pick,add_fee,pay,count", got)
	}
	pick := sigByName(t, tableModel, "pick")
	if len(pick.Params) != 2 || pick.Params[0] != (Param{Name: "b", Type: "Bool"}) || pick.Params[1] != (Param{Name: "s", Type: "Status"}) || pick.Result != "Status" {
		t.Fatalf("pick = %+v, want (b: Bool, s: Status) -> Status", pick)
	}
	if count := sigByName(t, tableModel, "count"); count.Params[0].Type != "List<Status>" {
		t.Fatalf("count = %+v, want the parameter type List<Status>", count)
	}
	special := Sigs(sigText)
	if len(special) != 2 {
		t.Fatalf("first lines = %+v, want twice and keep: a def with no result type is left out", special)
	}
	twice := sigByName(t, sigText, "twice")
	if len(twice.Params) != 2 || twice.Params[0] != (Param{Name: "~f", Type: "U32 -> U32"}) {
		t.Fatalf("twice = %+v, want the first parameter ~f with the type U32 -> U32", twice)
	}
	if keep := sigByName(t, sigText, "keep"); keep.Params[0].Name != "+s" || keep.Result != "Status & Nat" {
		t.Fatalf("keep = %+v, want the parameter +s and the result Status & Nat", keep)
	}
}

// TestEnumTypes checks that only a type whose every constructor has no field is an enum type.
func TestEnumTypes(t *testing.T) {
	enums := EnumTypes(tableModel)
	if got := strings.Join(enums["Status"], ","); got != "Pending,Paid,Cancelled" {
		t.Fatalf("Status = %s, want Pending,Paid,Cancelled", got)
	}
	if _, ok := enums["Order"]; ok || len(enums) != 1 {
		t.Fatalf("enums = %v, want only Status: Order has fields", enums)
	}
}

// TestTableFor checks which def gets a table, with which values, and the reason for a def with no table.
func TestTableFor(t *testing.T) {
	enums := EnumTypes(tableModel)
	numbers := map[string][]int64{"add_fee.total": {0, 100}, "keep.n": {7}}

	pick, reason := TableFor(sigByName(t, tableModel, "pick"), enums, numbers)
	if reason != "" || len(pick.Params) != 2 || pick.Params[0].Kind != "bool" || pick.Params[1].Kind != "enum" || strings.Join(pick.Params[1].Names, ",") != "Pending,Paid,Cancelled" {
		t.Fatalf("pick = %+v, reason %q, want a bool and an enum parameter", pick, reason)
	}
	fee, reason := TableFor(sigByName(t, tableModel, "add_fee"), enums, numbers)
	if reason != "" || fee.Params[0].Kind != "number" || len(fee.Params[0].Numbers) != 2 {
		t.Fatalf("add_fee = %+v, reason %q, want a number parameter with 2 values", fee, reason)
	}
	keep, reason := TableFor(sigByName(t, sigText, "keep"), map[string][]string{"Status": {"A", "B"}}, numbers)
	if reason != "" || keep.Params[0].Name != "s" || keep.Params[0].Kind != "enum" || keep.Params[1].Kind != "number" {
		t.Fatalf("keep = %+v, reason %q, want the parameter s with no mark, as an enum", keep, reason)
	}

	noTable := []struct {
		sig  Sig
		want string
	}{
		{sigByName(t, tableModel, "pay"), "which has no finite list of values"},
		{sigByName(t, tableModel, "count"), "which has no finite list of values"},
		{sigByName(t, sigText, "twice"), "is not a value at run time"},
		{Sig{Name: "add_fee", Params: []Param{{Name: "other", Type: "Nat"}}, Result: "Nat"}, "model.md names no values for it under ## Values"},
		{Sig{Name: "adder", Params: []Param{{Name: "b", Type: "Bool"}}, Result: "U32 -> U32"}, "the result is a function"},
	}
	for _, tc := range noTable {
		if _, reason := TableFor(tc.sig, enums, numbers); !strings.Contains(reason, tc.want) {
			t.Fatalf("%s: reason = %q, want %q", tc.sig.Name, reason, tc.want)
		}
	}

	var many []string
	for i := 0; i < 101; i++ {
		many = append(many, "C")
	}
	big := Sig{Name: "big", Params: []Param{{Name: "a", Type: "E"}, {Name: "b", Type: "E"}, {Name: "c", Type: "E"}}, Result: "E"}
	if _, reason := TableFor(big, map[string][]string{"E": many}, nil); !strings.Contains(reason, "more than 10000 rows") {
		t.Fatalf("big: reason = %q, want the row limit", reason)
	}
}

// rowText writes a row in one short form: the inputs, then the output or the error.
func rowText(r Row) string {
	in, _ := json.Marshal(r.In)
	return string(in) + "=" + string(r.Out) + r.Error
}

// TestTableRowsWithTheRealBend builds the rows of three defs with the real Bend binary and node. It is skipped on a
// machine that has not both.
func TestTableRowsWithTheRealBend(t *testing.T) {
	if !exists(bendBin()) {
		t.Skip("the Bend binary is not installed")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is not installed")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "MODEL.bend"), []byte(tableModel), 0o644); err != nil {
		t.Fatal(err)
	}
	enums := EnumTypes(tableModel)
	numbers := map[string][]int64{"add_fee.total": {0, 100}}
	var defs []TableDef
	for _, name := range []string{"cancel", "pick", "add_fee"} {
		def, reason := TableFor(sigByName(t, tableModel, name), enums, numbers)
		if reason != "" {
			t.Fatalf("%s gets no table: %s", name, reason)
		}
		defs = append(defs, def)
	}
	rows, err := Checker{}.TableRows(dir, defs, os.Getenv("PATH"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"cancel":  `["Pending"]="Cancelled" ["Paid"]="Paid" ["Cancelled"]="Cancelled"`,
		"pick":    `[true,"Pending"]="Pending" [true,"Paid"]="Paid" [true,"Cancelled"]="Cancelled" [false,"Pending"]="Pending" [false,"Paid"]="Pending" [false,"Cancelled"]="Pending"`,
		"add_fee": `[0]=5 [100]=105`,
	}
	for name, w := range want {
		var parts []string
		for _, r := range rows[name] {
			parts = append(parts, rowText(r))
		}
		if got := strings.Join(parts, " "); got != w {
			t.Fatalf("rows of %s:\n got %s\nwant %s", name, got, w)
		}
	}
}
