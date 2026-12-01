# sharp-print-bridge

Print from **Macs** to a **Sharp AR-6020D** that is plugged into a **Windows PC** by USB.

The basic AR-6020D only understands Sharp's Windows-only print language (SPLC). Sharp
makes no Mac driver for it unless the optional network (AR-NB7 N) and PostScript
(MX-PK10) kits are fitted. Sharing the printer from Windows doesn't help either:
Windows passes Mac jobs to the printer unchanged, and nothing prints.

This project makes the Windows PC do the translation:

```
 Mac ──IPP (PDF)──▶  sharpbridge service on the Windows PC ──Sharp Windows driver──▶ USB ──▶ AR-6020D
 Windows PC ──SMB──▶  the PC's normal printer share       ──Sharp Windows driver──▶ USB ──▶ AR-6020D
```

- **`sharpbridge.exe`** is a small Windows service. Macs see it as a normal network
  printer (IPP Everywhere / AirPrint style), with no Mac driver needed. It prints each
  PDF it receives through the Sharp's own Windows driver, using
  [SumatraPDF](https://www.sumatrapdfreader.org/).
- **Sharp Printer Setup (Mac)** finds the print PC on the network and adds or repairs
  the printer in one click.
- **SharpPrinterSetup.exe (Windows)** connects other Windows PCs to the shared Sharp.
  Windows installs the driver from the print PC the first time.

Not affiliated with or endorsed by Sharp Corporation. "Sharp" and "AR-6020D" are
used only to describe the printer this works with.

## What you need

- A Windows 10 (1809 or later) or Windows 11 **64-bit** PC with the Sharp AR-6020D
  installed by USB, using Sharp's Windows driver. Share the printer if Windows PCs
  should use it too.
- Macs on the same local network, running macOS 13 or later.
- The PC must be on for Macs to print.

## Building

On a Mac with Go 1.23+ and Swift 5.9+ (Command Line Tools are enough):

```bash
# 1. SumatraPDF portable 64-bit (not included in this repo, GPLv3):
#    download SumatraPDF-<version>-64.zip from https://www.sumatrapdfreader.org/
#    and save the exe inside it as third_party/SumatraPDF.exe
scripts/build-windows.sh        # -> dist/windows/{sharpbridge.exe, SharpPrinterSetup.exe, SumatraPDF.exe}
mac/build-app.sh                # -> dist/mac/Sharp Printer Setup.app (+ .zip), ad-hoc signed
```

Tests:

```bash
go test -race ./...
GOOS=windows GOARCH=amd64 go vet ./...
cd mac && swift run SetupCoreChecks
```

## Installing

1. **On the Windows PC:** follow [docs/HOST-INSTALL.md](docs/HOST-INSTALL.md). In short,
   run `sharpbridge.exe install` from an Administrator Command Prompt.
2. **On each Mac or Windows PC:** follow [docs/FIRST-TIME-SETUP.md](docs/FIRST-TIME-SETUP.md).
   Open the setup app and click **Connect printer**.

## How it works

- **No addresses are configured anywhere.** The bridge builds its printer URIs from
  the address each client used. It advertises itself over Bonjour as `_ipp._tcp`, with
  the TXT key `bridge=sharp-print-bridge`, through the built-in Windows DNS-SD API.
  It tells the setup apps its Windows share name at `http://<pc>:631/info.json`.
- **Printer choice:** the bridge picks the Windows printer whose name or driver
  contains `AR-6020`. To use a different printer, set `windows_printer` in
  `sharpbridge.json`.
- **One job at a time, in order.** After handing a job to Windows, the bridge watches
  the Windows print queue. If the printer is offline or out of paper, the job is
  removed and the Mac is told "Sharp printer is offline or out of paper", instead of
  "completed" (and printing hours later).
- **Restarts:** the service starts automatically (delayed start, after the Print
  Spooler) and is restarted by Windows on failure. If the printer isn't found yet at
  boot, it keeps looking every 30 seconds. Job numbers persist across restarts.
- **Firewall:** the installer allows TCP 631 from the local subnet only. The bridge
  has no authentication, so use it on a trusted LAN.

### Configuration (optional)

`C:\Program Files\SharpBridge\sharpbridge.json`:

| key | default | meaning |
|---|---|---|
| `port` | `631` | IPP port |
| `advertised_name` | `Sharp AR-6020D` | name Macs see |
| `location` | `Shared from <PC name>` | location Macs see |
| `windows_printer` | *(auto)* | exact Windows printer name to use |
| `share_name` | *(auto)* | pick the printer by its share name instead |
| `job_timeout_seconds` | `300` | base time per job; +30 s per MB of PDF |
| `max_job_bytes` | `209715200` | largest accepted job (200 MB) |

## Limits

- Black-and-white only (as the printer is). B4/B5 paper sizes are untested.
- A job being printed when the Windows PC restarts may be lost; print it again.
- The apps are not code-signed. On first launch, macOS needs **System Settings →
  Privacy & Security → Open Anyway**, and Windows SmartScreen needs **More info →
  Run anyway**.

## License

MIT, see [LICENSE](LICENSE). SumatraPDF is a separate program under GPLv3 and is not
part of this repository.
