# Desain Mode Routing Mihombreng

Status: tahap 1-5 terimplementasi (commit per tahap di branch fix/openwrt-function); tahap 6 live-test matriks di router belum — lihat scripts/live-routing-matrix.sh.
Basis kode: branch `fix/openwrt-function` @ `4dd5b84`.
Bahasa: dokumen desain, bukan janji rilis.

## 1. Prinsip (keputusan user, tidak dinegosiasikan ulang)

1. **Fokus utama TUN.** TUN adalah mode transparan utama dan satu-satunya
   yang bersih secara userspace.
2. **Userspace, tidak menyentuh aturan firewall asli OpenWrt (fw4).**
   Mihombreng tidak menyisipkan rule ke chain fw4, tidak menulis ulang
   ruleset fw4, tidak mengubah policy zone. Satu-satunya sentuhan yang
   diizinkan di mode TUN murni adalah mendaftarkan device TUN sebagai
   anggota zone `lan` via UCI — memberi tahu fw4 bahwa interface baru ini
   anggota zone yang sudah ada, supaya fw4 menggenerate accept-nya
   sendiri. Tanpa itu fw4 menolak forward LAN→TUN (insiden live
   2026-12-16: Wi-Fi no internet, semua health hijau).
3. **Pengecualian AGH.** Kombinasi AdGuard Home di depan memang memaksa
   sentuhan konfigurasi router: DHCP option 6 eksplisit, dnsmasq pindah
   port, `dns-hijack` dicabut. Itu harga integrasi dua sistem, dibatasi
   pada dimensi AGH-front (lihat §6), bukan alasan menyentuh fw4.
4. **Tujuan utama Linux server/desktop, OpenWrt target tambahan.**
   Semua integrasi OpenWrt (UCI, fw4, dnsmasq) harus no-op total di
   Linux generik. Sudah berlaku: `isOpenWrt()` di `openwrt.go`.
5. **Satu manajer routing.** Mihomo auto-route untuk TUN; mihombreng
   untuk TProxy. Tidak pernah dua-duanya. Mode adalah satu nilai tunggal
   untuk TCP+UDP (`backend/pkg/config/routing.go`), mixed/redirect
   ditolak API dan dinormalisasi saat load file lama.
6. **Ganti mode tidak boleh nge-break.** Setiap pergantian adalah
   transaksi: teardown lama → setup baru → verifikasi invariant →
   gagal berarti rollback ke mode lama, bukan internet mati.
7. **Anti tambal-sulam.** Setiap mode punya kontrak yang sama
   (§4). Mode baru atau perubahan mode yang tidak memenuhi kontrak
   tidak masuk.

Yang secara eksplisit **tidak** dilakukan: mengambil alih routing manual
ala Nikki/OpenClash untuk TUN (marking + table sendiri paralel dengan
auto-route). Itu sumber race tiga lapis versi awal mihombreng dan sudah
dicabut. Yang dicuri dari Nikki hanya kelengkapan tambalannya: hotplug
pemulihan, test profile sebelum start, bypass cgroup service router.

## 2. Kondisi sekarang per mode (audit kode @ 4dd5b84)

### 2.1 Fondasi yang sudah benar

- **Lifecycle lock** `lifecycleMu` (`mihomo_service.go`) menserialkan
  Start/Stop/Restart/UpdateAppConfig/RestoreState/crash-restart/
  health re-apply. Lock kedua di `NftablesService.mu`.
- **Rollback ganti config**: `restartLocked(previousRouting)` — start
  dengan routing baru gagal → config routing dikembalikan, disimpan,
  core distart ulang dengan routing lama.
- **Invariant + self-healing**: `checkRoutingHealth` memeriksa
  `RoutingInvariant`, pelanggaran memicu satu re-apply idempotent
  ter-debounce lewat lifecycle lock (`maybeReapplyRouting`).
- **Cleanup sempit**: hanya state milik sendiri (tabel
  `mihombreng_tproxy`/`mihombreng_redirect`, legacy TUN persis
  mark200/table200/prio100 + rule fw4 ber-UserData "Mihombreng TUN").
  State auto-route Mihomo (table 2022, rule prioritas 9000-an) tidak
  pernah disentuh.
- **Normalisasi mode tunggal** di load, di API, di WebUI
  (`web/src/lib/routing-mode.ts`), dan defensif di `SetupRouting`.
- **Bridge sysctl TProxy** (`bridge-nf-call-*`) menyimpan nilai asli ke
  state file sebelum diubah dan memulihkannya, termasuk setelah crash
  controller.

### 2.2 TUN — benar, dengan catatan

- `tun.go:Setup` tidak memasang rule sendiri: cleanup legacy, tunggu
  device, `ensureTunZone` (UCI zone lan, idempotent, reload fw4 bila
  live ruleset basi). `adjustMihomoConfig` memaksa
  `tun.enable/device/stack/auto-route/auto-detect-interface`.
- Invariant TUN memeriksa device ada **dan** fw4 menerima forward
  (`accept_to_lan` live, fallback UCI). Ini pelajaran insiden
  2026-12-16 dan sudah benar.
- Lubang:
  - Invariant tidak memeriksa route/rule auto-route Mihomo
    (table 2022). `GetHealthDetails` memeriksanya untuk tampilan,
    tapi invariant yang memicu self-healing tidak. Device ada + zone
    benar + auto-route hilang = hijau palsu kelas berikutnya.
  - `GetHealthDetails.fakeip` hardcode `true` — bukan pengukuran.
  - Bypass MAC/IP tidak diterapkan di TUN (hanya warning log).
    Harus dinyatakan di UI, bukan diam-diam tidak bekerja.
  - Tidak ada hotplug pemulihan: core restart membuat ulang device,
    zone UCI persisten jadi aman, tapi tidak ada yang memverifikasi
    segera; menunggu tick health berikutnya.

### 2.3 TProxy — berfungsi, invariant dangkal, DNS belum AGH-aware

- Tabel nft sendiri `inet mihombreng_tproxy` (prerouting/output
  mangle, bypass set reserved/MAC/IP, chain DNS), policy routing
  mark `0x80`/mask `0xFF` → table 80, pref 1024, route local via lo.
  Tabel sendiri adalah desain yang benar: tidak hilang saat fw4
  reload, cleanup = drop tabel.
- Lubang:
  - **Invariant hanya memeriksa tabel ada.** Rule mark/table 80,
    route local, port TProxy core (7894) listening, bridge sysctl —
    tidak ada yang diperiksa. Tabel ada tapi rule hilang = hijau
    palsu. `GetHealthDetails` TProxy menghardcode `port: true` dan
    `traffic: true`.
  - **Chain DNS TProxy meng-redirect DNS (IPv6) ke port 1053
    hardcode**, melewati AGH bila AGH di depan. `agh_front` hanya
    mencabut `tun.dns-hijack`; di mode TProxy dia tidak mengubah
    perilaku DNS sama sekali. Kombinasi TProxy+AGH saat ini diam-diam
    salah.
  - `addPolicyRouting` mengabaikan error `RouteReplace`/`RuleAdd`
    (return value dibuang). Setup bisa "sukses" tanpa policy routing.
  - `adjustMihomoConfig` tidak memastikan `tproxy-port` core cocok
    dengan 7894 yang diasumsikan tabel, dan tidak memastikan
    `routing-mark` core (mark `0x100` diasumsikan bypass). Config
    user yang beda = blackhole tanpa peringatan.
  - Bridge sysctl adalah switch global kernel; di OpenWrt bridged
    LAN ini menyentuh perilaku di luar mihombreng. Sudah disimpan/
    dipulihkan dengan benar, tapi harus masuk invariant dan dokumen
    risiko mode TProxy.
  - Belum pernah live-test di OpenWrt STB user. TUN sudah, TProxy
    belum. Klaim apa pun soal TProxy di OpenWrt saat ini belum
    terbukti.

### 2.4 Disable — bersih, satu celah AGH

- `shouldSetupRoutingFor` false → `SetupRouting` tidak dipanggil saat
  start; stop selalu `CleanupAllRouting` (termasuk cabut zone TUN).
  Ganti TUN→Disable lewat restart bersih.
- Celah: `agh_front: true` + mode Disable tidak pernah menjalankan
  `ensureDHCPOption6` (hanya di `SetupRouting`), padahal kebutuhan
  DHCP option 6 tidak tergantung mode routing. Invariant AGH juga
  tidak pernah diperiksa karena health check return lebih awal saat
  routing disable.

### 2.5 Ganti mode — transaksi setengah jadi

Yang sudah ada: lock, teardown total saat stop, setup mode baru saat
start, rollback routing bila start gagal.

Lubangnya:

1. **`SetupRouting` cleanup-first tanpa verifikasi akhir.** Dia
   membersihkan semua mode dulu, memasang mode target, lalu return
   sukses tanpa menjalankan invariant mode target. Setup yang
   setengah berhasil (mis. policy routing gagal diam-diam) dinyatakan
   sukses; health check baru menangkapnya belakangan — atau tidak,
   bila invariantnya dangkal (§2.3).
2. **Cleanup error di `SetupRouting` hanya di-log**, setup lanjut.
   Sisa state mode lama bisa hidup berdampingan dengan mode baru.
3. **Rollback hanya routing, bukan config utuh.** `UpdateAppConfig`
   mengganti seluruh config sebelum restart; rollback mengembalikan
   `Routing` saja. Field lain yang ikut berubah tetap baru walau
   start gagal.
4. **`stopLocked` mengabaikan parameter `cleanupRouting`**
   (`_ = cleanupRouting`) — cleanup selalu semua mode. Aman hari ini
   karena cleanup sempit, tapi kontraknya bohong dan menutupi
   pertanyaan "state mode apa yang sebenarnya terpasang".
5. **Tidak ada catatan state terpasang.** Controller tidak tahu mode
   apa yang sedang terpasang di kernel; dia menebak dari config.
   Crash di tengah transaksi + restart controller = `RestoreState`
   start bersih (bagus), tapi tidak ada verifikasi bahwa sisa state
   mode lama benar-benar hilang sebelum mode baru dipasang selain
   cleanup-first yang error-nya ditoleransi (poin 2).
6. **`dns-hijack` satu arah.** AGH-front mencabutnya dari config core;
   mematikan AGH-front tidak mengembalikannya. Ganti dimensi AGH
   on→off diam-diam mengubah perilaku DNS permanen.
7. **Jendela tanpa routing saat re-apply.** Self-healing memanggil
   `SetupRouting` yang cleanup-first: ada jendela trafik tidak
   ter-routing/blackhole. Untuk TUN jendelanya kecil (zone), untuk
   TProxy tabel di-drop lalu dibuat ulang.

## 3. Model state

Dua dimensi ortogonal, tidak pernah dicampur jadi mode keempat:

```
mode routing : tun | tproxy | disable        (satu nilai, TCP=UDP)
agh_front    : bool                          (dimensi DNS)
platform     : openwrt | linux               (deteksi, bukan config)
```

State yang diakui sistem, dicatat eksplisit (rencana §7 tahap 1):

- `desired`: dari config (mode + agh_front).
- `installed`: mode yang terakhir berhasil setup **dan** lulus
  invariant, beserta timestamp dan detail invariant terakhir.
  Disimpan di memori + state file kecil agar crash controller tidak
  menghilangkan pengetahuan ini.
- `healthy`: hasil invariant terakhir atas `installed`.

Aturan: `installed != desired` adalah kondisi error yang terlihat di
API/UI, bukan diam-diam. Health tidak pernah hijau dari config saja.

## 4. Kontrak per mode

Setiap mode mengimplementasikan kontrak yang sama. Mode yang tidak
bisa memenuhi kontrak tidak dirilis.

```go
type Mode interface {
    Name() RoutingMode
    // Preflight: prasyarat tanpa mengubah state (privilege, modul
    // kernel, port core, konflik table/mark, test profile core).
    Preflight(cfg) []Issue
    // Setup: idempotent. Dipanggil dua kali = hasil sama.
    // Hanya memasang state milik mode ini, bernama jelas.
    Setup(cfg) error
    // Cleanup: idempotent, hanya menghapus state milik mode ini,
    // error dikembalikan, tidak ditoleransi diam-diam oleh pemanggil
    // transaksi.
    Cleanup() error
    // Invariant: memeriksa kegagalan nyata mode ini di kernel/live
    // system, bukan keberadaan file/config. (ok, detail, checkable)
    Invariant(cfg) (bool, string, bool)
}
```

### 4.1 TUN (utama)

- Setup: cleanup legacy sempit; tunggu device; OpenWrt: daftarkan
  device ke zone lan via UCI. Tidak ada tabel nft, tidak ada
  mark/table sendiri.
- Cleanup: cabut device dari zone lan; cleanup legacy. Tidak
  menyentuh table 2022/rule auto-route.
- Invariant: device ada dan up; route default table 2022 dev device
  ada; rule lookup 2022 ada; OpenWrt: fw4 `accept_to_lan` menerima
  device. (Dua item tengah adalah tambahan dari kondisi sekarang.)
- Preflight: `mihomo -t` profile lulus; device name valid; tidak ada
  tabel `mihombreng_tproxy` yatim dari mode lain.

### 4.2 TProxy (kompatibilitas, wajib benar)

- Setup: tabel sendiri `inet mihombreng_tproxy` (tetap; jangan
  ganti nama tanpa migrasi cleanup nama lama), policy routing
  mark/table, bridge sysctl dengan state file. Semua error
  dikembalikan — tidak ada return value dibuang.
- Cleanup: drop tabel, hapus rule/route persis milik sendiri,
  pulihkan bridge sysctl dari state file.
- Invariant: tabel ada **dan** chain prerouting/output ada; rule
  mark `0x80`→table 80 (v4+v6) ada; route local table 80 ada; port
  TProxy core listening; bridge sysctl sesuai state. (Semua kecuali
  item pertama adalah tambahan.)
- Preflight: `kmod-nft-tproxy`/`kmod-nft-socket` tersedia di OpenWrt;
  table 80 dan mark `0x80` tidak dipakai pihak lain; `tproxy-port`
  dan `routing-mark` config core diselaraskan oleh
  `adjustMihomoConfig` atau ditolak dengan pesan jelas — bukan
  diasumsikan.
- DNS: chain DNS TProxy menghormati `agh_front` (§6). Port DNS core
  dibaca dari config, bukan hardcode 1053.

### 4.3 Disable

- Setup: tidak memasang apa pun; memastikan tidak ada sisa state mode
  lain (invariant negatif).
- Cleanup: sama dengan cleanup semua mode.
- Invariant: tidak ada tabel `mihombreng_*`, tidak ada rule
  mark/table milik sendiri, device TUN tidak terdaftar di zone lan.
  Hijau berarti benar-benar bersih, bukan "tidak diperiksa".

### 4.4 Redirect — dihapus, tetap dihapus

Mode redirect sudah dicabut dari schema/UI/API. `RedirectService`
tersisa hanya untuk cleanup tabel legacy `mihombreng_redirect`.
Rencana: pertahankan cleanup-nya selamanya (murah), jangan hidupkan
lagi modenya. TProxy menutup kebutuhan transparan non-TUN.

## 5. Transaksi ganti mode

Satu jalur untuk semua pemicu (UI, API, config file, scheduled
restart, crash restart): di bawah `lifecycleMu`.

```
1. snapshot desired lama (mode + agh_front + config utuh terkait)
2. preflight mode baru        -> gagal: tidak ada state berubah, error
3. test profile core (mihomo -t dengan config hasil adjust)
                               -> gagal: tidak ada state berubah, error
4. stop core; cleanup mode terpasang (error = abort transaksi,
   laporkan; jangan lanjut dengan sisa state)
5. adjust config core untuk mode baru (termasuk agh_front dua arah)
6. start core; tunggu ready (proses + device bila TUN + controller)
7. setup mode baru
8. invariant mode baru (+ invariant AGH bila aktif)
                               -> gagal: rollback (langkah 4-8 dengan
                                  snapshot lama), error ke pemanggil
9. catat installed = desired; simpan config
```

Aturan tambahan:

- Rollback mengembalikan **config utuh** yang relevan, bukan hanya
  routing (§2.5 poin 3).
- Cleanup error menghentikan transaksi. Toleransi cleanup hanya
  boleh di jalur self-healing re-apply mode yang sama, dan tetap
  dicatat sebagai health tidak sehat sampai invariant lulus.
- Re-apply self-healing tidak cleanup-first secara membabi buta:
  perbaiki yang invariantnya gagal (mis. zone hilang → ensure zone;
  tabel hilang → setup tabel). Setup idempotent membuat ini aman
  tanpa jendela blackhole yang tidak perlu.
- Ganti mode saat core mati: hanya config yang berubah; transaksi
  penuh jalan saat start berikutnya, dan `installed` dinyatakan
  "belum terpasang", bukan dianggap mode baru aktif.
- Setiap langkah menulis log terstruktur mode lama → mode baru +
  hasil invariant, supaya kegagalan bisa diaudit tanpa menebak.

## 6. AGH-front sebagai dimensi terpisah

`agh_front` mengubah perilaku DNS di semua mode, bukan mode routing:

| Aspek | agh_front=false | agh_front=true |
|---|---|---|
| TUN `dns-hijack` | sesuai config user | dicabut saat adjust; **dikembalikan** saat dimatikan (simpan nilai asli user, jangan satu arah) |
| TProxy chain DNS | redirect ke DNS core | tidak redirect; DNS klien ke AGH |
| DHCP option 6 (OpenWrt) | tidak disentuh | dipastikan eksplisit bila dnsmasq ≠ :53, **termasuk mode Disable** |
| Invariant | — | option 6 ada; AGH :53 menjawab (probe lokal, bukan asumsi) |

Catatan jujur: mihombreng tidak mengelola AGH itu sendiri (tidak
start/stop AGH, tidak menulis config AGH). Dimensi ini hanya
menyelaraskan sisi Mihomo/DHCP agar rantai klien→AGH→Mihomo tidak
dilewati atau diputus. Mengelola AGH adalah produk lain.

## 7. Self-healing dan kejadian eksternal

| Kejadian | TUN | TProxy | Disable |
|---|---|---|---|
| fw4 reload | zone UCI persisten; invariant verifikasi live chain; re-apply = ensure zone | tabel sendiri tidak disentuh fw4; invariant verifikasi tabel+rule | invariant negatif |
| Core restart/crash | device dibuat ulang; zone tetap; invariant route 2022; hotplug/netlink watcher memicu cek segera, bukan tunggu tick | tabel+rule tetap; invariant port core; core naik lagi = pulih | — |
| Controller restart | RestoreState start bersih; installed dicocokkan dengan kernel sebelum dinyatakan sehat | sama; bridge sysctl dipulihkan dari state file bila mode bukan TProxy | cleanup sisa, invariant negatif |
| Reboot router | auto-start core → transaksi setup penuh → invariant | sama + prasyarat modul kernel dicek preflight | tidak ada state |
| User ubah UCI/fw4 manual | invariant menangkap, re-apply memperbaiki, health merah sampai lulus | sama | sisa state dibersihkan + dilaporkan |
| AGH mati (agh_front) | health merah detail AGH; routing tidak diutak-atik | sama | sama |

Prinsip: self-healing hanya memperbaiki state milik mihombreng.
Kegagalan milik sistem lain (AGH mati, fw4 dihapus user) dilaporkan
sebagai health merah dengan detail, bukan ditambal diam-diam.

## 8. Matriks uji

Setiap rilis yang menyentuh routing wajib lulus matriks ini.
"Live" = di OpenWrt STB user dan satu Linux server; unit test mock
tidak menggantikan live untuk klaim OpenWrt.

Mode × AGH (setup + invariant + trafik klien nyata, bukan hanya
probe dari router):

- [ ] TUN, TUN+AGH, TProxy, TProxy+AGH, Disable, Disable+AGH

Transisi (semua pasangan, termasuk ke/dari Disable dan toggle AGH):

- [ ] TUN→TProxy, TProxy→TUN, TUN→Disable, Disable→TUN,
      TProxy→Disable, Disable→TProxy, AGH on→off, AGH off→on
- [ ] Transisi dengan setup sengaja digagalkan (mis. port TProxy
      ditempati) → rollback terbukti, mode lama tetap jalan
- [ ] Ganti mode saat core mati, lalu start

Kejadian eksternal per mode aktif:

- [ ] fw4 reload, core kill -9 + auto-restart, controller restart,
      reboot router, cabut zone manual, hapus tabel manual,
      hapus rule policy manual

Verifikasi klien (pelajaran 2026-12-16, wajib):

- [ ] Lease DHCP baru membawa DNS yang benar di semua kombinasi AGH
- [ ] Klien Wi-Fi membuka domain baru (bukan hanya IP/Telegram)
- [ ] Filter AGH terbukti di jalur klien saat agh_front
- [ ] Tidak ada sisa state mode lama setelah transisi (tabel, rule,
      zone, sysctl) — diperiksa, bukan diasumsikan

## 9. Urutan implementasi bertahap

Tahap 1 — fondasi transaksi (tanpa mengubah perilaku mode):
catat `installed` state; invariant akhir di `SetupRouting`;
cleanup error menghentikan transaksi ganti mode; rollback config
utuh; hapus parameter bohong `cleanupRouting`.

Tahap 2 — invariant jujur: TUN route/rule 2022; TProxy
rule/route/port/sysctl; Disable invariant negatif; buang hardcode
`fakeip`/`port`/`traffic` di health details (ukur atau hilangkan).

Tahap 3 — AGH dimensi penuh: TProxy chain DNS hormat agh_front;
port DNS dari config; `dns-hijack` dua arah; DHCP option 6 juga di
Disable; invariant AGH menjawab.

Tahap 4 — preflight: `mihomo -t` sebelum start; selaraskan/tolak
`tproxy-port`+`routing-mark`; cek modul kernel TProxy OpenWrt;
error `addPolicyRouting` tidak dibuang.

Tahap 5 — self-healing presisi: re-apply per kegagalan invariant
(bukan cleanup-first); watcher device TUN; health detail per mode
di API/UI termasuk `installed != desired`.

Tahap 6 — live-test matriks §8 di STB + Linux server, baru klaim
TProxy OpenWrt. UI: tampilkan mode terpasang vs diinginkan, status
invariant per mode, peringatan bypass tidak berlaku di TUN, toggle
`agh_front` (sekarang YAML/API saja).

Di luar rencana ini: mode campuran TCP/UDP, redirect, access control
cgroup, subscription manager. Itu keputusan produk terpisah; desain
di atas tidak menutupnya, tapi tidak membutuhkannya.

## 10. Risiko yang diterima secara sadar

- TProxy menyentuh nft/policy routing/bridge sysctl secara nyata.
  Itu harga mode kompatibilitas; dibatasi tabel sendiri + kontrak §4.2.
- Zone UCI adalah sentuhan konfigurasi fw4. Diterima karena
  alternatifnya (rule sisipan) lebih rapuh dan lebih menyentuh fw4.
- Invariant yang lebih dalam bisa false-negative di kernel/firmware
  eksotis; karena itu invariant mengembalikan `checkable=false`
  untuk yang tidak bisa diperiksa, dan health membedakan
  "tidak sehat" dari "tidak bisa diverifikasi".
