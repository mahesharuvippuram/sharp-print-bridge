# Printing to the Sharp AR-6020D: first-time setup

Do this once on your computer. After that the **Sharp AR-6020D** is in your normal
printer list and you print from any app as usual.

**If the Sharp ever disappears from your printer list, or printing stops working, open
the setup app again.** It checks everything and fixes it.

The Windows PC the Sharp is connected to (the "print PC") must be switched on.

---

## Mac

1. Open **Sharp Printer Setup.zip**. Drag **Sharp Printer Setup** into your
   **Applications** folder.
2. Open **Sharp Printer Setup** from Applications.
3. **The first time only**, macOS may say the app "can't be opened" or that Apple
   could not verify it. That happens because the app isn't registered with Apple. To
   allow it:
   1. Click **Done** (or **OK**).
   2. Open **System Settings → Privacy & Security**.
   3. Scroll down. Next to "Sharp Printer Setup was blocked", click **Open Anyway**.
   4. Enter your Mac password if asked, then click **Open Anyway** again.
4. The app looks for the print PC on your network:
   - If it can't find it, type the print PC's name or IP address (ask whoever set it
     up), then click **Connect**.
   - **Ready to print**: you're done. Click **Done**.
   - **Connect printer** (or **Repair printer**): click it. If your Mac asks for your
     password, enter it. After a few seconds it shows **Ready to print**.
   - **Printer PC … is off or not reachable**: make sure that PC is on and you're on
     the same network, then click **Retry**. Click **Change PC** if the PC has a new
     name or address.
5. Print as usual: **File → Print**, then choose **Sharp AR-6020D**. Two-sided
   printing, paper size (A4, A3, Letter…) and copies all work. The printer is
   black-and-white only.

## Windows

1. Open **SharpPrinterSetup.exe**.
2. **The first time only**, Windows may say "Windows protected your PC". Click
   **More info**, then **Run anyway**.
3. Type the print PC's name or IP address when asked. It's remembered for next time.
   An IT admin can skip this question with `SharpPrinterSetup.exe --host PRINT-PC`.
4. Then:
   - **Ready to print**: you're done.
   - "The Sharp printer is not set up on this computer. Connect printer?": click
     **Yes**. If Windows asks "Do you want to allow this app to make changes?", click
     **Yes**. This installs the Sharp driver, once.
   - **Printer PC … is off or not reachable**: turn that PC on, then click **Retry**.
     Click **Cancel** to enter a different PC.
5. You can make the Sharp your default printer when the app asks.

## Something wrong?

- **Nothing comes out:** check the Sharp has paper and is switched on, and that the
  print PC is on. Then open the setup app again.
- **Mac job says "Sharp printer is offline or out of paper":** fix the printer, then
  print again.
