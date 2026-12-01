# Installing the print bridge on the Windows PC

Do this once, on the Windows PC the Sharp AR-6020D is plugged into by USB. Macs will
then be able to print to the Sharp. Windows PCs keep printing the way they already do.

## Before you start

- The Sharp is installed on this PC with Sharp's Windows driver, and a test page prints.
- If Windows PCs should also use it: **Settings → Printers → the Sharp → Printer
  properties → Sharing → Share this printer**.
- Put these three files in one folder, for example `Desktop\SharpBridge`:
  - `sharpbridge.exe`
  - `SumatraPDF.exe`
  - `SharpPrinterSetup.exe` (for the other Windows PCs; not needed for this install)

## Install

1. Click **Start**, type `cmd`, right-click **Command Prompt**, then choose
   **Run as administrator**. Click **Yes**.
2. Go to the folder:

   ```
   cd %USERPROFILE%\Desktop\SharpBridge
   ```

3. Run:

   ```
   sharpbridge.exe install
   ```

   If Windows SmartScreen says "Windows protected your PC", click **More info**, then
   **Run anyway**.

4. You should see something like:

   ```
   Sharp printer found: "SHARP AR-6020D"
   Windows share: \\PRINT-PC\SHARP
   Bridge running at ipp://PRINT-PC:631/ipp/print
   ```

5. To check it from any computer on the network, open `http://<this PC's name>:631/`
   in a browser. It shows the bridge and the printer status.

The installer:

- copies the files to `C:\Program Files\SharpBridge\`;
- adds a Windows service, **Sharp AR-6020D Print Bridge**, which starts automatically
  a minute or two after boot and is restarted by Windows if it fails;
- adds one firewall rule, **SharpBridge IPP**, allowing port 631 from the local
  network only.

Running `install` again is safe. Use it to update to a new version.

### If it can't find the printer

The bridge looks for a printer whose name or driver contains `AR-6020`. If yours is
named differently, or there are several, the installer lists the printers on the PC.
Put the right name in `C:\Program Files\SharpBridge\sharpbridge.json`:

```json
"windows_printer": "Exact printer name"
```

Then run `sharpbridge.exe install` again.

## Checking it after a restart

```
sc qc SharpBridge
```

This should show `START_TYPE : 2 AUTO_START (DELAYED)`.

## Logs

`C:\ProgramData\SharpBridge\logs\sharpbridge.log` records every job (paper size,
two-sided, copies) and every error.

## Uninstall

From an Administrator Command Prompt:

```
"C:\Program Files\SharpBridge\sharpbridge.exe" uninstall
```

## Keep the PC on

Macs print *through* this PC. If it is off, asleep or restarting, Mac printing waits:
the job stays in the Mac's queue and goes through when the PC is back. If the PC
restarts *while* a job is printing, that one job may be lost, so print it again. Set
**Settings → System → Power → Sleep** to **Never** while plugged in.
