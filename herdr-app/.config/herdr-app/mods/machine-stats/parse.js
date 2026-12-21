// What each machine is asked, and how its answer becomes numbers. No Herdr imports, so
// `node --test` runs it (parse.test.mjs).
//
// Every reader returns the same shape, with null for what the machine can't tell:
//   { os, cpu, gpu, ram, disk, temp, tempFrom, watts, wattsFrom, cpuW, gpuW, more }
// Percentages are 0..100, temp in °C, power in W. `watts` is the headline number; `cpuW` and
// `gpuW` are its parts where the machine reports them. `more` is what the hover card adds (see
// `emptyMore`): names, clocks, per-core load, and used and total sizes in bytes.

// Tells the OS: "Darwin", "Linux", or "MINGW64_NT-..." (Git's sh on Windows).
export const UNAME = "uname -s";

// macOS and Linux: one POSIX sh script, key=value lines. Every read is guarded: an empty or
// missing file prints nothing for its key and the script goes on (shell arithmetic on an empty
// value would end it, losing every value after it).
//
// macOS uses macmon (brew install macmon) when it's there: CPU/GPU load, RAM, temperature and
// power without sudo, ~0.07 s of CPU. Without it: iostat for CPU (no process walk, unlike
// `top -l 2`, which costs ~0.9 s of CPU), ioreg for the GPU and vm_stat for RAM; no temp or power.
//
// Run with "full" as $1 (the collector's first read of a machine), it also prints what doesn't
// change: the CPU's name and whether the disk is an SSD or an HDD (diskutil costs ~0.06 s of CPU).
export const SH = String.raw`
export PATH="$PATH:/opt/homebrew/bin:/usr/local/bin:/usr/sbin:/sbin"
full=$1
disk() { df -kP "$1" 2>/dev/null | awk 'NR==2{gsub("%","",$5); if ($5 != "") print "disk="$5; printf "disk_total_kb=%.0f\ndisk_free_kb=%.0f\n", $2, $4}'; }
milli() { [ -r "$2" ] && awk -v k="$1" 'NF && $1 ~ /^-?[0-9]+$/ {printf "%s=%.1f\n", k, $1/1000; exit}' "$2" 2>/dev/null; }
nv() {
  command -v nvidia-smi >/dev/null 2>&1 || return 0
  nvidia-smi --query-gpu=utilization.gpu,temperature.gpu,power.draw,name,clocks.gr,memory.used,memory.total --format=csv,noheader,nounits 2>/dev/null \
    | head -1 | awk -F', *' 'NF>=7 {print "gpu="$1; print "gpu_temp="$2; print "gpu_power="$3; print "gpu_name="$4; print "gpu_mhz="$5; print "vram_used_mb="$6; print "vram_total_mb="$7}'
}
case "$(uname -s 2>/dev/null)" in
Darwin)
  echo os=mac
  if [ -d /System/Volumes/Data ]; then vol=/System/Volumes/Data; else vol=/; fi
  if [ "$full" = full ]; then
    printf 'cpu_name=%s\n' "$(sysctl -n machdep.cpu.brand_string 2>/dev/null)"
    diskutil info "$vol" 2>/dev/null | awk -F': *' '/Solid State/{print "disk_kind=" ($2 ~ /Yes/ ? "SSD" : "HDD"); exit}'
  fi
  sysctl -n kern.boottime 2>/dev/null | awk -v now="$(date +%s)" '{gsub(",", "", $4); if ($4 > 0) printf "uptime=%.0f\n", now - $4}'
  if command -v macmon >/dev/null 2>&1; then
    echo "macmon=$(macmon pipe -s 1 -i 400 2>/dev/null | head -1)"
  else
    iostat -n 0 -c 2 -w 1 2>/dev/null | awk 'END{if (NF >= 3) print "cpu="$1+$2}'
    ioreg -r -d 1 -c IOAccelerator 2>/dev/null | sed -n 's/.*"Device Utilization %"=\([0-9]*\).*/gpu=\1/p' | head -1
    vm_stat 2>/dev/null | awk -v ps="$(sysctl -n hw.pagesize)" -v mem="$(sysctl -n hw.memsize)" '
      /Pages active/{a=$3} /Pages wired down/{w=$4} /occupied by compressor/{c=$5}
      END{if (mem > 0) printf "ram=%.1f\nram_used_kb=%.0f\nram_total_kb=%.0f\n", 100*(a+w+c)*ps/mem, (a+w+c)*ps/1024, mem/1024}'
    sysctl -n vm.swapusage 2>/dev/null | awk '{t=$3; u=$6; sub("M", "", t); sub("M", "", u); if (t > 0) printf "swap_used_kb=%.0f\nswap_total_kb=%.0f\n", u*1024, t*1024}'
  fi
  memory_pressure -Q 2>/dev/null | awk '/System-wide memory free percentage:/{gsub("%","",$NF); if ($NF ~ /^[0-9]+$/) print "mem_pressure="(100-$NF)}'
  sysctl -n kern.memorystatus_vm_pressure_level 2>/dev/null | awk '/^[0-9]+$/{print "mem_pressure_level="$1}'
  disk "$vol"
  # Every local volume: the data volume (shown as /) and each /dev disk under /Volumes. Only local
  # volumes are asked, picked from mount's list (which asks no volume): a network share that
  # stopped answering would block df, and the whole read with it. APFS volumes of one container
  # share its space, so one stands for it (the data volume for its own: Recovery, say, is left
  # out). Which container is told by its name ("disk3" of /dev/disk3s5), not by equal sizes: two
  # reads of a busy disk's free space differ. A volume's name can hold anything but a newline
  # ("slot|one", "a  b", "Backup (old)", "end|", "new\name"): a line of mount's list is
  # "<device> on <path> (<options>)", cut at its ends, and the name is never split, never given
  # to echo (which reads "\n" as a newline) and never read back from df.
  # The list comes as two lines a volume: its container (or its device), then its path. What is
  # mounted last on a path is what is seen there: a volume a share was mounted over isn't asked.
  seen=" "
  while IFS= read -r key && IFS= read -r m; do
    case "$seen" in *" $key "*) continue;; esac
    set -- $(df -kP "$m" 2>/dev/null | awk 'NR==2 && $1 ~ /^\/dev\// {print $2, $4}')
    [ $# -eq 2 ] || continue
    seen="$seen$key "
    k=
    if [ "$full" = full ]; then
      k=$(diskutil info "$m" 2>/dev/null | awk -F': *' '/Solid State/{print ($2 ~ /Yes/) ? "SSD" : "HDD"; exit}')
    fi
    [ "$m" = "$vol" ] && m=/
    printf 'vol=%s|%s|%s|%s\n' "$1" "$2" "$k" "$m"
  done <<VOLS
$(mount 2>/dev/null | awk -v vol="$vol" -v n=0 '/ on \/.* \([^()]*\)$/ {
  o=$0; sub(/^.* \(/, ", ", o); sub(/\)$/, ",", o)
  m=$0; sub(/ \([^()]*\)$/, "", m); d=""
  if ($0 ~ /^\/dev\/[^ ]* on \//) {
    sub(/^\/dev\/[^ ]* on /, "", m)
    if (o ~ /, local,/ && (m == vol || m ~ /^\/Volumes\//)) { d=$1; sub(/^\/dev\//, "", d); if (o ~ /^, apfs,/) sub(/s[0-9]+(s[0-9]+)?$/, "", d) }
  } else sub(/^.* on \//, "/", m)
  if (!(m in at)) at[m]=n++
  key[at[m]]=d; path[at[m]]=m
} END {
  print ((vol in at) && key[at[vol]] != "" ? key[at[vol]] : "-"); print vol
  for (i=0; i<n; i++) if (key[i] != "" && path[i] != vol) { print key[i]; print path[i] }
}')
VOLS
  ;;
*)
  echo os=linux
  cpus() { awk '/^cpu/{printf "%s %.0f %.0f\n", $1, $2+$3+$4+$5+$6+$7+$8+$9, $5+$6}' /proc/stat 2>/dev/null; }
  rapl=/sys/class/powercap/intel-rapl:0/energy_uj
  # CPU power only when this account can read the counter already: most distributions keep it
  # root-only, and the mod doesn't change that (docs/machine-stats.md, "Linux CPU power").
  energy() { [ -r "$rapl" ] && cat "$rapl"; }
  s1=$(cpus); e1=$(energy 2>/dev/null)
  sleep 1
  s2=$(cpus); e2=$(energy 2>/dev/null)
  # The whole CPU ("cpu") and each core ("cpu0"...), from the two samples. The list is joined with
  # "sep": BusyBox awk reads "c (...)" as a call of a function c, and gave no cores at all.
  printf '%s\n%s\n' "$s1" "$s2" | awk 'NF==3 {
    if (!($1 in t)) { t[$1]=$2; i[$1]=$3; next }
    dt=$2-t[$1]; di=$3-i[$1]; v=(dt>0) ? 100*(dt-di)/dt : 0
    if ($1 == "cpu") { if (dt>0) printf "cpu=%.1f\n", v } else { c=c sep sprintf("%.0f", v); sep="," }
  } END { if (c != "") print "cores="c }'
  cat /sys/devices/system/cpu/cpu[0-9]*/cpufreq/scaling_cur_freq 2>/dev/null \
    | awk '$1>0 {s+=$1; n++} END{if (n) printf "cpu_mhz=%.0f\n", s/n/1000}' | grep . \
    || awk -F': *' '/^cpu MHz/{s+=$2; n++} END{if (n) printf "cpu_mhz=%.0f\n", s/n}' /proc/cpuinfo 2>/dev/null
  awk '{printf "uptime=%.0f\n", $1}' /proc/uptime 2>/dev/null
  if [ "$full" = full ]; then
    awk -F': *' '/^(model name|Model)/{print "cpu_name="$2; exit}' /proc/cpuinfo 2>/dev/null
    dev=$(df -P / 2>/dev/null | awk 'NR==2{print $1}')
    b=$(basename "$(readlink -f "$dev" 2>/dev/null || echo "$dev")")
    for f in "/sys/class/block/$b/queue/rotational" "/sys/class/block/$b/../queue/rotational"; do
      [ -r "$f" ] && { awk '{print "disk_kind=" ($1 == "1" ? "HDD" : "SSD")}' "$f"; break; }
    done
  fi
  echo "$e1 $e2" | awk 'NF==2 && $2>=$1 {printf "cpu_power=%.1f\n", ($2-$1)/1e6}'
  awk '/^MemTotal:/{t=$2} /^MemAvailable:/{a=$2} /^SwapTotal:/{st=$2} /^SwapFree:/{sf=$2}
    END{if (t) printf "ram=%.1f\nram_used_kb=%.0f\nram_total_kb=%.0f\n", 100*(1-a/t), t-a, t; if (st > 0) printf "swap_used_kb=%.0f\nswap_total_kb=%.0f\n", st-sf, st}' /proc/meminfo 2>/dev/null
  awk '/^some / { for (i=2; i<=NF; i++) if ($i ~ /^avg10=/) { sub(/^avg10=/, "", $i); print "mem_pressure="$i; exit } }' /proc/pressure/memory 2>/dev/null
  for h in /sys/class/hwmon/hwmon*; do
    case "$(cat "$h/name" 2>/dev/null)" in
      coretemp|k10temp|zenpower|cpu_thermal|soc_thermal) milli cpu_temp "$h/temp1_input" && break;;
    esac
  done
  milli zone_temp /sys/class/thermal/thermal_zone0/temp
  disk /
  # Every local disk: /dev devices, no loop (snaps), nothing under /boot, each device once, and
  # only where it is mounted on a folder (in a container the host's disk is mounted on single
  # files, /etc/hosts say). The mounts come from /proc/mounts and only those are asked: df with
  # no paths asks every mount, and an NFS or CIFS one that stopped answering would block it, and
  # the whole read with it. What is mounted last on a path is what is seen there: a disk a
  # share was mounted over isn't asked either. A mount's name can hold anything but a newline:
  # it is kept as /proc/mounts has it (its \040 for a space undone), never split, never given
  # to echo (which reads "\n" as a newline) and never read back from df (which prints a tab as "?").
  seen=" "
  while IFS= read -r m; do
    [ -d "$m" ] || continue
    set -- $(df -kP "$m" 2>/dev/null | awk 'NR==2 && $1 ~ /^\/dev\// && $1 !~ /^\/dev\/loop/ {print $1, $2, $4}')
    [ $# -eq 3 ] || continue
    case "$seen" in *" $1 "*) continue;; esac
    seen="$seen$1 "
    b=$(basename "$(readlink -f "$1" 2>/dev/null || echo "$1")"); k=
    for f in "/sys/class/block/$b/queue/rotational" "/sys/class/block/$b/../queue/rotational"; do
      [ -r "$f" ] && { k=$(awk '{print ($1 == "1") ? "HDD" : "SSD"}' "$f"); break; }
    done
    printf 'vol=%s|%s|%s|%s\n' "$2" "$3" "$k" "$m"
  done <<MOUNTS
$(awk -v n=0 '{ if (!($2 in at)) at[$2]=n++; dev[at[$2]]=$1; path[at[$2]]=$2 }
END { for (i=0; i<n; i++) if (dev[i] ~ /^\/dev\// && dev[i] !~ /^\/dev\/loop/ && path[i] !~ /^\/boot(\/|$)/) {
  m=path[i]; gsub(/\\040/, " ", m); gsub(/\\011/, "\t", m); gsub(/\\134/, "\\", m); print m
} }' /proc/mounts 2>/dev/null)
MOUNTS
  nv
  ;;
esac
`;

// Windows, every poll: typeperf (one sample, ~0.3 s of CPU) and nvidia-smi (~0.05 s), not
// PowerShell (~0.75 s, whose own start shows up in the CPU load and power it reads).
// typeperf takes counter names only in the Windows display language, and rejects them all when it
// knows none ("No valid counters"). These are the English names: WIN_ONCE asks Windows for each
// one's local name (PdhAddEnglishCounter), and winCounters() hands typeperf those.
export const WIN_COUNTERS = [
  // Every core and the total: "(0,3)" is group 0, core 3; "(_Total)" is the whole CPU.
  "\\Processor Information(*)\\% Processor Utility",
  // The base clock, and the share of it the cores run at now (over 100 under turbo).
  "\\Processor Information(_Total)\\Processor Frequency",
  "\\Processor Information(_Total)\\% Processor Performance",
  "\\Memory\\Available Bytes",
  "\\Memory\\% Committed Bytes In Use",
  // Every drive: the system drive for the row, every lettered one for the card.
  "\\LogicalDisk(*)\\% Free Space",
  "\\LogicalDisk(*)\\Free Megabytes",
  "\\Paging File(_Total)\\% Usage",
  "\\System\\System Up Time",
  // Intel RAPL, CPU package, in mW. No admin needed; absent on most AMD CPUs.
  "\\Energy Meter(RAPL_Package0_PKG)\\Power",
];

// The local names, by Windows itself: PdhAddEnglishCounter takes an English path on any language,
// and after a first collection PdhGetCounterInfo gives the path as this Windows names it. Not a
// table of our own: it knows every language and every counter set, and the names that read the
// same in English across counter sets ("Power"). A counter this machine doesn't have comes back
// empty. A path with "(*)" that PDH won't take is asked with "(_Total)" and given its "*" back.
// About 0.4 s, once per enabled period (compiling the C#); in a try, so a PowerShell that can't load it
// (Constrained Language Mode) keeps the English names, as before.
//
// typeperf then names its columns by those local names, but not in an encoding Herdr reads: to a
// pipe it writes each name with WideCharToMultiByte in the OEM code page (850 on a German
// Windows, 932 on a Japanese one), a look-alike where that code page has one and "_" for a
// letter it doesn't have (tried on Windows 11 with names of each kind, before and after
// `chcp 65001`, which changed nothing). Herdr reads a program's output as UTF-8, so
// such a name arrives mangled: "ü" as U+FFFD, a Japanese letter as one or two of them, sometimes
// with a stray "\" (0x5C is the second byte of many). What it was can't be told from that. So
// Seen() makes the same call for a local path's object and counter names and writes those bytes
// straight to the pipe ("seen_<i>=<object><tab><counter>"): they reach the parser through the
// same reading, mangled the very same way, and are compared with typeperf's header as they are.
// No single quote in the C#: it sits in a PowerShell string.
const PDH_LOCAL = String.raw`using System; using System.Runtime.InteropServices;
public static class HerdrPdh {
  [DllImport("pdh.dll", CharSet = CharSet.Unicode)] static extern uint PdhOpenQueryW(string s, IntPtr u, out IntPtr q);
  [DllImport("pdh.dll", CharSet = CharSet.Unicode)] static extern uint PdhAddEnglishCounterW(IntPtr q, string p, IntPtr u, out IntPtr c);
  [DllImport("pdh.dll")] static extern uint PdhCollectQueryData(IntPtr q);
  [DllImport("pdh.dll", CharSet = CharSet.Unicode)] static extern uint PdhGetCounterInfoW(IntPtr c, bool e, ref uint n, IntPtr b);
  [DllImport("pdh.dll")] static extern uint PdhCloseQuery(IntPtr q);
  static string Ask(string path) {
    IntPtr q, c;
    if (PdhOpenQueryW(null, IntPtr.Zero, out q) != 0) return null;
    try {
      if (PdhAddEnglishCounterW(q, path, IntPtr.Zero, out c) != 0) return null;
      PdhCollectQueryData(q);
      uint n = 0;
      PdhGetCounterInfoW(c, false, ref n, IntPtr.Zero);
      if (n == 0) return null;
      IntPtr b = Marshal.AllocHGlobal((int)n);
      try {
        if (PdhGetCounterInfoW(c, false, ref n, b) != 0) return null;
        /* PDH_COUNTER_INFO_W: six 4-byte fields, two DWORD_PTRs, then szFullPath. */
        return Marshal.PtrToStringUni(Marshal.ReadIntPtr(b, 24 + 2 * IntPtr.Size));
      } finally { Marshal.FreeHGlobal(b); }
    } finally { PdhCloseQuery(q); }
  }
  public static string Local(string path) {
    string p = Ask(path);
    if (p == null && path.Contains("(*)")) { p = Ask(path.Replace("(*)", "(_Total)")); if (p != null) p = p.Replace("(_Total)", "(*)"); }
    return p;
  }
  [DllImport("kernel32.dll", CharSet = CharSet.Unicode)] static extern int WideCharToMultiByte(uint cp, uint flags, string s, int n, byte[] b, int nb, byte[] d, IntPtr u);
  /* A name as typeperf writes it to a pipe: code page 1 is CP_OEMCP, no flags (best fit), "_" (95) where the code page has no such letter. An OEM code page that is UTF-8 (65001) refuses a stand-in letter and needs none: asked again without one. */
  static byte[] Oem(string s) {
    byte[] b = new byte[s.Length * 4 + 1];
    int n = WideCharToMultiByte(1, 0, s, s.Length, b, b.Length, new byte[] { 95, 0 }, IntPtr.Zero);
    if (n <= 0) n = WideCharToMultiByte(1, 0, s, s.Length, b, b.Length, null, IntPtr.Zero);
    if (n <= 0) return null;
    Array.Resize(ref b, n);
    return b;
  }
  /* "seen_<i>=<object><tab><counter>" for a local path, shaped as the English one it was asked by: "\Object(instance)\Counter" or "\Object\Counter". */
  public static void Seen(int i, string english, string local) {
    if (string.IsNullOrEmpty(local)) return;
    int c = local.LastIndexOf((char)92);
    if (c < 1) return;
    int o = local.LastIndexOf((char)92, c - 1) + 1;
    string obj = local.Substring(o, c - o);
    if (english.Contains("(")) { int p = obj.LastIndexOf((char)40); if (p < 1) return; obj = obj.Substring(0, p); }
    byte[] a = Oem(obj), z = Oem(local.Substring(c + 1));
    if (a == null || z == null) return;
    byte[] k = System.Text.Encoding.ASCII.GetBytes("seen_" + i + "=");
    byte[] line = new byte[k.Length + a.Length + 1 + z.Length + 2];
    k.CopyTo(line, 0); a.CopyTo(line, k.Length); line[k.Length + a.Length] = 9; z.CopyTo(line, k.Length + a.Length + 1);
    line[line.Length - 2] = 13; line[line.Length - 1] = 10;
    Console.Out.Flush();
    System.IO.Stream s = Console.OpenStandardOutput();
    s.Write(line, 0, line.Length);
    s.Flush();
  }
}`;

// Windows, asked once per machine, what the row needs: the system drive, the installed RAM
// (typeperf has available memory but no total), the local name of each of WIN_COUNTERS, and
// that name as typeperf will write it (PDH_LOCAL).
// -ErrorAction Stop: without it a failed Get-CimInstance still exits 0 (tried on Windows 11),
// and the RAM size would be kept empty; with it the exit code is 1 and the call is asked again.
export const WIN_ONCE = [
  // Changing Console.OutputEncoding also changes the console code page. On Russian
  // Windows PDH then returns English names while the next typeperf process expects
  // Russian. Encode only the stdout stream and keep Seen()'s raw OEM lines in order.
  "$writer = [IO.StreamWriter]::new([Console]::OpenStandardOutput(), [Text.UTF8Encoding]::new($false))",
  "$writer.AutoFlush = $true",
  "[Console]::SetOut($writer)",
  'Write-Output "drive=$env:SystemDrive"',
  'Write-Output ("ram_total=" + (Get-CimInstance Win32_ComputerSystem -ErrorAction Stop).TotalPhysicalMemory)',
  // counter_0= ... the local name of each of WIN_COUNTERS, in order (empty when it has none),
  // each followed by its seen_ line (PDH_LOCAL), in a try of its own: the names matter more.
  `try { Add-Type -TypeDefinition '${PDH_LOCAL.replace(/\n\s*/g, " ")}' -ErrorAction Stop; $i = 0; foreach ($p in @(${WIN_COUNTERS.map((c) => `'${c}'`).join(", ")})) { $l = [HerdrPdh]::Local($p); Write-Output ("counter_" + $i + "=" + $l); try { [HerdrPdh]::Seen($i, $p, $l) } catch {}; $i++ } } catch {}`,
].join("; ");

// The hover card's extras, a call of their own after WIN_ONCE, allowed to fail: the CPU's name,
// each drive's kind (SSD or HDD), label and size, and the page file's size. Loading the Storage
// module (Get-PhysicalDisk, Get-Partition, Get-Volume) can take seconds on a cold machine or one
// with many disks; if this call times out, the row still has its drive and RAM size. Each part is
// in a try: one of them failing doesn't fail the rest. A part that got through says so last
// ("got_cpu=1"), so the collector knows which ones to ask again: EXTRA_PARTS names them, with
// the fields of parseWinOnce's answer each one brings.
export const EXTRA_PARTS = { cpu: ["cpuName"], disk: ["diskKind"], kinds: ["kinds"], volumes: ["labels", "sizes"], swap: ["swapTotal"] };
const part = (name, script) => `try { ${script}; Write-Output "got_${name}=1" } catch {}`;
export const WIN_EXTRA = [
  // Windows PowerShell writes to a pipe in the console's OEM code page, which turns a drive
  // label's letters past ASCII into "?" or U+FFFD: UTF-8 instead, with no BOM to stick to the
  // first key.
  "[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false",
  part("cpu", 'Write-Output ("cpu_name=" + ((Get-CimInstance Win32_Processor -ErrorAction Stop | Select-Object -First 1).Name).Trim())'),
  part("disk", '$n = (Get-Partition -DriveLetter $env:SystemDrive[0] -ErrorAction Stop).DiskNumber; Write-Output ("disk_kind=" + (Get-PhysicalDisk -ErrorAction Stop | Where-Object DeviceId -eq "$n" | Select-Object -First 1).MediaType)'),
  // Each lettered drive's kind and label, for the card's disk list.
  part("kinds", '$pd = @{}; Get-PhysicalDisk -ErrorAction Stop | ForEach-Object { $pd["$($_.DeviceId)"] = $_.MediaType }; Get-Partition -ErrorAction Stop | Where-Object DriveLetter | ForEach-Object { Write-Output ("kind_" + $_.DriveLetter + "=" + $pd["$($_.DiskNumber)"]) }'),
  part("volumes", 'Get-Volume -ErrorAction Stop | Where-Object DriveLetter | ForEach-Object { Write-Output ("label_" + $_.DriveLetter + "=" + $_.FileSystemLabel); Write-Output ("size_" + $_.DriveLetter + "=" + $_.Size) }'),
  part("swap", 'Write-Output ("swap_total_mb=" + (Get-CimInstance Win32_PageFileUsage -ErrorAction Stop | Measure-Object AllocatedBaseSize -Sum).Sum)'),
].join("; ");

/**
 * The counters for typeperf: the local names WIN_ONCE found (`once.counters`), less those this
 * machine doesn't have; the English names when it found none (an older answer, or PDH failed).
 */
export const winCounters = (once) => (once?.counters ? once.counters.filter(Boolean) : WIN_COUNTERS);

export const TYPEPERF_TAIL = ["-sc", "1"];
export const NVIDIA_ARGS = ["--query-gpu=utilization.gpu,temperature.gpu,power.draw,name,clocks.gr,memory.used,memory.total", "--format=csv,noheader,nounits"];

export const num = (v) => {
  const n = typeof v === "number" ? v : parseFloat(v);
  return Number.isFinite(n) ? n : null;
};
const first = (...pairs) => pairs.find(([v]) => v != null) ?? [null, null];
const clamp = (v) => (v == null ? null : Math.min(100, Math.max(0, v)));
const KB = 1024, MB = 1024 ** 2;
const bytes = (v, unit) => { const n = num(v); return n == null ? null : n * unit; };
const list = (v) => (v ? String(v).split(",").map(num).filter((n) => n != null).map(clamp) : null);
const name = (v) => (v && String(v).trim() && !/^\[?N\/A\]?$/i.test(String(v).trim()) ? String(v).trim() : null);
const kind = (v) => (/^(SSD|SCM)$/i.test(v ?? "") ? "SSD" : /^HDD$/i.test(v ?? "") ? "HDD" : null);
const pressureLevel = (v) => ({ 1: "normal", 2: "warn", 4: "critical" }[num(v)] ?? null);

/**
 * What the hover card adds, all null when a machine can't tell it. Sizes are bytes, clocks MHz.
 * `cores` is each core's load (0..100) on Linux and Windows; on a Mac with macmon `clusters` has
 * the performance and efficiency cores instead: [{ label: "P", mhz, cores: [load...] }].
 * `gpuMem` is the GPU's share of a Mac's unified memory. `uptime` is in seconds. `disks` is every
 * local disk, the system one first: [{ mount: "/" or "C:", label, kind: "SSD" | "HDD" | null, total, free }].
 */
export const emptyMore = () => ({
  cpuName: null, cpuMHz: null, cores: null, clusters: null,
  gpuName: null, gpuMHz: null, vramUsed: null, vramTotal: null, gpuMem: null,
  ramUsed: null, ramTotal: null, swapUsed: null, swapTotal: null,
  diskTotal: null, diskFree: null, diskKind: null, disks: null, uptime: null,
});

// The system disk first, then by mount; `system` marks it (the row's disk figure is its own), and
// none is marked when the list doesn't have it (a container's overlay root, say).
const sortDisks = (disks, system) => (disks.length
  ? disks.map((d) => ({ ...d, system: d.mount === system }))
    .sort((a, b) => (a.system ? -1 : b.system ? 1 : a.mount.localeCompare(b.mount)))
  : null);

/** Power from its parts: [sum, what it counts], e.g. [85.2, "CPU+GPU"]; [null, null] with neither. */
export function parts(cpuW, gpuW) {
  const named = [[cpuW, "CPU"], [gpuW, "GPU"]].filter(([v]) => v != null);
  if (!named.length) return [null, null];
  return [named.reduce((a, [v]) => a + v, 0), named.map(([, n]) => n).join("+")];
}

/** `uname -s` output to an OS: "mac", "linux", "windows" (Git's sh), or null. */
export function osFromUname(text) {
  const s = String(text ?? "").trim();
  if (/^Darwin/.test(s)) return "mac";
  if (/^Linux/.test(s)) return "linux";
  if (/^(MINGW|MSYS|CYGWIN)/i.test(s)) return "windows";
  return null;
}

/** The SH script's answer. */
export function parseSh(text) {
  const kv = {};
  const vols = [];
  // The script's lines end in a newline alone: a carriage return before it is the line's own.
  for (const line of String(text ?? "").split("\n")) {
    const i = line.indexOf("=");
    if (i <= 0) continue;
    const key = line.slice(0, i).trim();
    if (key !== "vol") { kv[key] = line.slice(i + 1).trim(); continue; }
    // vol=<total kB>|<free kB>|<kind>|<mount>, the mount last and as it came (not trimmed),
    // since it can hold anything: "|", a space or a carriage return at its end.
    const [total, free, k, ...mount] = line.slice(i + 1).split("|");
    if (num(total) > 0 && mount.length) vols.push({ mount: mount.join("|"), label: null, kind: kind(k), total: num(total) * KB, free: (num(free) ?? 0) * KB });
  }
  const out = {
    os: kv.os ?? null, cpu: clamp(num(kv.cpu)), gpu: clamp(num(kv.gpu)), ram: clamp(num(kv.ram)), disk: clamp(num(kv.disk)),
    memPressure: clamp(num(kv.mem_pressure)), memPressureLevel: pressureLevel(kv.mem_pressure_level),
    cpuW: num(kv.cpu_power), gpuW: num(kv.gpu_power),
  };
  const more = {
    ...emptyMore(),
    cpuName: name(kv.cpu_name), cpuMHz: num(kv.cpu_mhz), cores: list(kv.cores),
    gpuName: name(kv.gpu_name), gpuMHz: num(kv.gpu_mhz),
    vramUsed: bytes(kv.vram_used_mb, MB), vramTotal: bytes(kv.vram_total_mb, MB),
    ramUsed: bytes(kv.ram_used_kb, KB), ramTotal: bytes(kv.ram_total_kb, KB),
    swapUsed: bytes(kv.swap_used_kb, KB), swapTotal: bytes(kv.swap_total_kb, KB),
    diskTotal: bytes(kv.disk_total_kb, KB), diskFree: bytes(kv.disk_free_kb, KB),
    diskKind: kind(kv.disk_kind), disks: sortDisks(vols, "/"), uptime: num(kv.uptime),
  };
  out.more = more;
  let temp = first([num(kv.cpu_temp), "CPU"], [num(kv.zone_temp), "CPU"], [num(kv.gpu_temp), "GPU"]);
  let watts = parts(out.cpuW, out.gpuW);
  if (kv.macmon) {
    try {
      const j = JSON.parse(kv.macmon);
      if (j.cpu_usage_pct != null) out.cpu = clamp(j.cpu_usage_pct * 100);
      if (Array.isArray(j.gpu_usage)) out.gpu = clamp(j.gpu_usage[1] * 100);
      if (j.memory?.ram_total) out.ram = clamp((100 * j.memory.ram_usage) / j.memory.ram_total);
      temp = first([num(j.temp?.cpu_temp_avg), "CPU"], [num(j.temp?.gpu_temp_avg), "GPU"]);
      watts = first([num(j.sys_power), "system"], [num(j.all_power), "chip"]);
      out.cpuW = num(j.cpu_power);
      out.gpuW = num(j.gpu_power);
      // Each cluster's clock and its cores' load. Newer macmon has cpu_tiers; older has the two.
      const tiers = Array.isArray(j.cpu_tiers) ? j.cpu_tiers.map((x) => [x.label, x.freq_mhz, x.cores])
        : [["P", j.pcpu_freq_mhz ?? j.pcpu_usage?.[0], j.pcpu_cores], ["E", j.ecpu_freq_mhz ?? j.ecpu_usage?.[0], j.ecpu_cores]];
      const clusters = tiers
        .filter(([, , cores]) => Array.isArray(cores) && cores.length)
        .map(([label, mhz, cores]) => ({ label: String(label ?? "?"), mhz: num(mhz), cores: cores.map((c) => clamp(num(c.scaled_ratio ?? c.active_ratio) * 100)) }))
        .sort((a, b) => (a.label === "P" ? -1 : b.label === "P" ? 1 : 0));
      if (clusters.length) more.clusters = clusters;
      more.gpuMHz = num(j.gpu_freq_mhz ?? j.gpu_usage?.[0]);
      more.gpuMem = num(j.gpu_mem_in_use);
      if (j.memory?.ram_total) { more.ramUsed = num(j.memory.ram_usage); more.ramTotal = num(j.memory.ram_total); }
      if (j.memory?.swap_total) { more.swapUsed = num(j.memory.swap_usage); more.swapTotal = num(j.memory.swap_total); }
      if (num(j.uptime) != null) more.uptime = num(j.uptime);
    } catch { /* a cut line: keep what the rest said */ }
  }
  out.temp = temp[0]; out.tempFrom = temp[1];
  out.watts = watts[0]; out.wattsFrom = watts[1];
  return out;
}

/**
 * WIN_ONCE's answer, and WIN_EXTRA's: { drive: "C:", ramTotal, cpuName, diskKind, swapTotal, kinds, labels, sizes, got, counters, seen }
 * (null for what's missing; kinds, labels and sizes in bytes by "D:"; got the parts of
 * EXTRA_PARTS that got through; counters the local name of each of WIN_COUNTERS, null for one
 * this machine doesn't have; seen each one's object and counter names as typeperf's header will
 * read, { object, counter }, or null).
 */
export function parseWinOnce(text) {
  const kv = {}, seenAs = {};
  for (const line of String(text ?? "").split(/\r?\n/)) {
    const i = line.indexOf("=");
    if (i <= 0) continue;
    const key = line.slice(0, i).trim();
    // seen_N=<object><tab><counter>, kept as it came: it is compared with typeperf's header as that came.
    const n = /^seen_(\d+)$/.exec(key);
    if (n) {
      const [object, counter, ...more] = line.slice(i + 1).split("\t");
      if (object && counter && !more.length) seenAs[n[1]] = { object, counter };
    } else kv[key] = line.slice(i + 1).trim();
  }
  const drive = /^[A-Za-z]:$/.test(kv.drive ?? "") ? kv.drive.toUpperCase() : null;
  // kind_D=HDD, label_D=Backup, size_D=<bytes>: each lettered drive's.
  const kinds = {}, labels = {}, sizes = {};
  for (const [k, v] of Object.entries(kv)) {
    if (/^size_[A-Za-z]$/.test(k) && num(v) > 0) sizes[`${k[5].toUpperCase()}:`] = num(v);
    const m = /^(kind|label)_([A-Za-z])$/.exec(k);
    if (m && m[1] === "kind" && kind(v)) kinds[`${m[2].toUpperCase()}:`] = kind(v);
    if (m && m[1] === "label" && name(v)) labels[`${m[2].toUpperCase()}:`] = name(v);
  }
  const got = Object.keys(EXTRA_PARTS).filter((p) => kv[`got_${p}`] === "1");
  // counter_N=<local path>, one per WIN_COUNTERS; all of them or none.
  const counters = WIN_COUNTERS.map((_, i) => kv[`counter_${i}`]);
  const found = counters.every((c) => c != null) && counters.some(Boolean) ? counters.map((c) => c || null) : null;
  const seen = found && WIN_COUNTERS.map((_, i) => (found[i] && seenAs[i]) || null);
  return { drive, ramTotal: num(kv.ram_total), cpuName: name(kv.cpu_name), diskKind: kind(kv.disk_kind), swapTotal: bytes(kv.swap_total_mb, MB), kinds, labels, sizes, got, counters: found, seen: seen?.some(Boolean) ? seen : null };
}

// One CSV line, quoted fields.
function csv(line) {
  const out = [];
  const re = /"((?:[^"]|"")*)"|([^,]+)|(?<=,)(?=,|$)/g;
  for (const m of line.matchAll(re)) out.push((m[1] ?? m[2] ?? "").replace(/""/g, '"'));
  return out;
}

// An English path of WIN_COUNTERS: "\Object(instance)\Counter" -> { object, instance (or null), counter }.
function split(path) {
  const m = /^\\([^\\(]+)(?:\(([^)]*)\))?\\(.+)$/.exec(path);
  return m && { object: m[1], instance: m[2] ?? null, counter: m[3] };
}
// A local path's object and counter names, cut the way its English path is shaped (`instance`:
// whether it has one), since a local name can hold "(" itself ("Freier Speicherplatz (%)"). As
// Seen() cuts it in PDH_LOCAL.
function splitLocal(path, instance) {
  const c = path.lastIndexOf("\\");
  if (c < 1) return null;
  let object = path.slice(path.lastIndexOf("\\", c - 1) + 1, c);
  if (instance) {
    const p = object.lastIndexOf("(");
    if (p < 1) return null;
    object = object.slice(0, p);
  }
  return object && c + 1 < path.length ? { object, counter: path.slice(c + 1) } : null;
}
/**
 * What typeperf was asked for, in the order asked (winCounters()): each counter's English parts,
 * and the names its columns can carry (`forms`): as this Windows has them (`local`, an intact
 * header), and as typeperf writes them to a pipe and Herdr reads them (`seen`, parseWinOnce).
 */
function asked(local, seen) {
  return WIN_COUNTERS.map((path, i) => {
    const en = split(path), l = local[i] ? splitLocal(local[i], en.instance != null) : null;
    if (!l) return null;
    const s = seen?.[i];
    return { en, forms: s && !(s.object === l.object && s.counter === l.counter) ? [l, s] : [l] };
  }).filter(Boolean);
}

// The instance a header column has when it is this counter's ("" for a counter without one), else
// undefined. The column is "\\HOST\<object>(<instance>)\<counter>": read from its end, since a
// mangled name (and a mangled HOST) can hold a "\" that isn't one. Names are compared whole and
// exactly as they came, never by what a mangled letter looks like, and not in another case
// either: two letters of code page 932 can differ by their second byte being "A" or "a".
function instanceIn(column, { en, forms }) {
  for (const f of forms) {
    if (!column.endsWith(`\\${f.counter}`)) continue;
    const rest = column.slice(0, column.length - f.counter.length - 1);
    if (en.instance == null) {
      if (rest.endsWith(`\\${f.object}`)) return "";
      continue;
    }
    const open = `\\${f.object}(`, at = rest.endsWith(")") ? rest.lastIndexOf(open, rest.length - open.length - 1) : -1;
    if (at < 0) continue;
    const instance = rest.slice(at + open.length, -1);
    if (en.instance === "*" || instance.toLowerCase() === en.instance.toLowerCase()) return instance;
  }
  return undefined;
}

// typeperf's header names columns as this Windows does ("\\HOST\Arbeitsspeicher\Verfügbare
// Bytes"), and to a pipe not in an encoding Herdr reads (PDH_LOCAL): each back to its English
// name, so the parser reads every language alike. The instance stays: "_Total", "C:" and core
// numbers aren't translated.
//
// A column is a counter's when it carries one of that counter's names, whole (`instanceIn`).
// Mostly that is one counter. But two counters' names can read the same once mangled (every
// letter "_" on a Windows whose OEM code page has none of its display language's letters), and
// then the columns that read alike, with the same instance, are one each of the counters they
// fit, in the order asked: typeperf gives its columns in the order of its arguments. When there
// aren't as many such columns as counters (typeperf left one out), which is which can't be told,
// and none of them is read: a figure missing, never a wrong one. A column that fits no counter
// is left as it is.
function english(names, local, seen) {
  if (!local) return names;
  const list = asked(local, seen), out = [...names];
  const alike = new Map(); // the counters some columns fit, and with which instance -> those columns
  for (let i = 1; i < names.length; i++) {
    const fits = [];
    list.forEach((a, j) => {
      const instance = instanceIn(names[i], a);
      if (instance !== undefined) fits.push({ j, instance });
    });
    if (!fits.length) continue;
    const key = fits.map((f) => `${f.j}:${f.instance.toLowerCase()}`).join("|");
    if (!alike.has(key)) alike.set(key, []);
    alike.get(key).push({ i, fits });
  }
  for (const columns of alike.values()) {
    if (columns.length !== columns[0].fits.length) continue;
    columns.forEach(({ i, fits }, n) => {
      const { en } = list[fits[n].j];
      out[i] = `\\${en.object}${en.instance == null ? "" : `(${fits[n].instance})`}\\${en.counter}`;
    });
  }
  return out;
}

/**
 * typeperf's answer: the header names each column ("\\HOST\Memory\Available Bytes"), and the
 * first data line holds the sample. Columns are matched by their counter's name, since typeperf
 * leaves out counters it doesn't know. `local` and `seen` are parseWinOnce's `counters` and
 * `seen`: the names a Windows in another language gives its columns. Returns { cpu, availBytes,
 * diskFree, cpuW }.
 */
export function parseTypeperf(text, drive = "C:", local = null, seen = null) {
  const lines = String(text ?? "").split(/\r?\n/).filter((l) => l.startsWith('"'));
  const head = lines.findIndex((l) => l.startsWith('"(PDH-CSV'));
  const none = { cpu: null, availBytes: null, memPressure: null, diskFree: null, cpuW: null, cores: null, cpuMHz: null, diskFreeMB: null, pagingPct: null, uptime: null, drives: null };
  if (head < 0 || !lines[head + 1]) return none;
  const names = english(csv(lines[head]), local, seen);
  // A Windows that writes "19,4" for 19.4 (typeperf follows the regional format on some).
  // typeperf writes -1 for a counter that has no valid data just then (and ends with an error,
  // the rest of its sample good): no figure, not a figure of -1. None of these goes below zero.
  const values = csv(lines[head + 1]).map((v) => { const n = num(/^-?\d+,\d+$/.test(v) ? v.replace(",", ".") : v); return n == null || n < 0 ? null : n; });
  const pick = (re) => {
    const i = names.findIndex((n) => re.test(n));
    return i > 0 ? values[i] : null;
  };
  const mW = pick(/\\Energy Meter\([^)]*\)\\Power$/i);
  // Each core, in group and core order (typeperf sorts "0,10" before "0,2").
  const cores = [];
  names.forEach((n, i) => {
    const m = /\\Processor Information\((\d+),(\d+)\)\\% Processor Utility$/i.exec(n);
    if (m && i > 0 && values[i] != null) cores.push([+m[1], +m[2], clamp(values[i])]);
  });
  cores.sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  // Each lettered drive's % free and free MB ("HarddiskVolume5" and "_Total" are left out).
  const drives = new Map();
  names.forEach((n, i) => {
    const m = /\\LogicalDisk\(([A-Za-z]:)\)\\(% Free Space|Free Megabytes)$/i.exec(n);
    if (!m || i === 0 || values[i] == null) return;
    const d = drives.get(m[1].toUpperCase()) ?? {};
    d[/%/.test(m[2]) ? "pct" : "mb"] = values[i];
    drives.set(m[1].toUpperCase(), d);
  });
  const sys = drives.get(String(drive).toUpperCase()) ?? {};
  const base = pick(/\\Processor Information\(_Total\)\\Processor Frequency$/i);
  const perf = pick(/\\Processor Information\(_Total\)\\% Processor Performance$/i);
  return {
    cpu: pick(/\\Processor Information\(_Total\)\\% Processor Utility$/i),
    availBytes: pick(/\\Memory\\Available Bytes$/i),
    memPressure: pick(/\\Memory\\% Committed Bytes In Use$/i),
    diskFree: sys.pct ?? null,
    cpuW: mW == null ? null : mW / 1000,
    cores: cores.length ? cores.map((c) => c[2]) : null,
    cpuMHz: base != null && perf != null ? (base * perf) / 100 : base,
    diskFreeMB: sys.mb ?? null,
    drives: drives.size ? [...drives].map(([letter, d]) => ({ letter, pct: d.pct ?? null, mb: d.mb ?? null })) : null,
    pagingPct: pick(/\\Paging File\(_Total\)\\% Usage$/i),
    uptime: pick(/\\System\\System Up Time$/i),
  };
}

/**
 * nvidia-smi's answer ("9, 42, 26.89, NVIDIA GeForce RTX 3090, 210, 1140, 24576"): { gpu, gpuTemp,
 * gpuW, gpuName, gpuMHz, vramUsed, vramTotal } of the first GPU, or nulls.
 */
export function parseNvidia(text) {
  const line = String(text ?? "").split(/\r?\n/).find((l) => l.trim());
  const f = (line ?? "").split(",").map((s) => s.trim());
  return {
    gpu: num(f[0]), gpuTemp: num(f[1]), gpuW: num(f[2]),
    gpuName: name(f[3]), gpuMHz: num(f[4]), vramUsed: bytes(f[5], MB), vramTotal: bytes(f[6], MB),
  };
}

/** A Windows poll from its parts. `once` is parseWinOnce's answer. */
export function windowsStats(perf, nvidia, once) {
  const ram = perf.availBytes != null && once?.ramTotal ? 100 * (1 - perf.availBytes / once.ramTotal) : null;
  const watts = parts(perf.cpuW, nvidia.gpuW);
  return {
    os: "windows",
    // % Processor Utility can pass 100 under turbo, as Task Manager's does before it clamps.
    cpu: clamp(perf.cpu), gpu: clamp(nvidia.gpu), ram: clamp(ram),
    memPressure: clamp(perf.memPressure), memPressureLevel: null,
    disk: clamp(perf.diskFree == null ? null : 100 - perf.diskFree),
    temp: nvidia.gpuTemp, tempFrom: nvidia.gpuTemp == null ? null : "GPU",
    watts: watts[0], wattsFrom: watts[1], cpuW: perf.cpuW, gpuW: nvidia.gpuW,
    more: {
      ...emptyMore(),
      cpuName: once?.cpuName ?? null, cpuMHz: perf.cpuMHz ?? null, cores: perf.cores ?? null,
      gpuName: nvidia.gpuName ?? null, gpuMHz: nvidia.gpuMHz ?? null,
      vramUsed: nvidia.vramUsed ?? null, vramTotal: nvidia.vramTotal ?? null,
      ramUsed: ram == null ? null : once.ramTotal - perf.availBytes, ramTotal: once?.ramTotal ?? null,
      swapUsed: once?.swapTotal && perf.pagingPct != null ? (once.swapTotal * perf.pagingPct) / 100 : null,
      swapTotal: once?.swapTotal || null,
      diskFree: perf.diskFreeMB == null ? null : perf.diskFreeMB * MB,
      diskTotal: perf.diskFreeMB != null && perf.diskFree > 0 ? (perf.diskFreeMB * MB * 100) / perf.diskFree : null,
      diskKind: once?.diskKind ?? null, uptime: perf.uptime ?? null,
      // A drive's size from its free MB and % free; a full one (0% free) from Get-Volume's size.
      disks: sortDisks((perf.drives ?? []).filter((d) => d.mb != null).map((d) => ({
        mount: d.letter, label: once?.labels?.[d.letter] ?? null, kind: once?.kinds?.[d.letter] ?? null,
        total: d.pct > 0 ? (d.mb * MB * 100) / d.pct : once?.sizes?.[d.letter] ?? null, free: d.mb * MB,
      })).filter((d) => d.total > 0), once?.drive ?? "C:"),
    },
  };
}

/**
 * What a row shows, rounded as drawn: two reads with the same key look the same, so the
 * collector publishes (and every mod redraws) only when this changes.
 */
export function shownKey(s) {
  if (!s) return "";
  const r = (v) => (v == null ? "" : Math.round(v));
  // The card draws a failed read's message too (not while names are hidden).
  return [s.os, r(s.cpu), r(s.gpu), r(s.ram), r(s.disk), r(s.memPressure), s.memPressureLevel ?? "", r(s.temp), s.tempFrom, r(s.watts), s.wattsFrom, r(s.cpuW), r(s.gpuW), s.error ?? "", moreKey(s.more)].join("|");
}

// The hover card's figures, as coarse as it draws them (stats-row.js): a core's bar in its 14 px,
// a clock in 10 MHz from 1 GHz ("2.05 GHz") and in MHz below, a size in 0.1 GB, the uptime in
// whole hours. Each change is one more write, so a busy machine's card costs about one write per read.
// Every figure the card draws is here, also the ones it works out: "free" beside used and total
// (their difference can cross a tenth when neither does), and a disk's own percentage.
function moreKey(m) {
  if (!m) return "";
  const step = (v) => (v == null ? "" : Math.round((Math.min(100, Math.max(0, v)) / 100) * 14));
  const d = (v, unit = 0.1 * 2 ** 30) => (v == null ? "" : Math.round(v / unit));
  const less = (a, b) => (a == null || b == null ? "" : d(a - b));
  const mhz = (v) => (v == null ? "" : v >= 1000 ? `${Math.round(v / 10)}0` : Math.round(v));
  return [
    m.cpuName, mhz(m.cpuMHz), (m.cores ?? []).map(step).join(","),
    (m.clusters ?? []).map((c) => `${c.label}${mhz(c.mhz)}:${c.cores.map(step).join(",")}`).join(" "),
    m.gpuName, mhz(m.gpuMHz), d(m.vramUsed), d(m.vramTotal), less(m.vramTotal, m.vramUsed), d(m.gpuMem),
    d(m.ramUsed), d(m.ramTotal), less(m.ramTotal, m.ramUsed), d(m.swapUsed), d(m.swapTotal),
    d(m.diskTotal), d(m.diskFree), less(m.diskTotal, m.diskFree), m.diskKind, m.uptime == null ? "" : Math.floor(m.uptime / 3600),
    (m.disks ?? []).map((x) => `${x.mount}:${x.system ? 1 : 0}:${x.label ?? ""}:${x.kind ?? ""}:${d(x.total)}:${d(x.free)}:${less(x.total, x.free)}:${x.total > 0 ? Math.round((100 * (x.total - x.free)) / x.total) : ""}`).join(","),
  ].join("/");
}
