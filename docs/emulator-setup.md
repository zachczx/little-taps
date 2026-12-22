# Set up an emulator for Little Taps

Little Taps works by tapping through the Small Wonder app on an Android device. The simplest device to use is an emulator, which is an Android phone in a window on your PC. Your own phone stays out of it: you do not need to plug it in or turn on its developer options, which some banking apps object to.

You do this once. Most of the time goes on downloads, which come to several gigabytes.

## What you need

- 64-bit Windows 10 or 11. Google recommends 16 GB of memory and 16 GB of free disk space for the emulator; with less, it may run slowly.
- Your Small Wonder sign-in.
- A Google account, to install Small Wonder from the Play Store.

## 1. Install Android Studio

1. Download Android Studio from [developer.android.com/studio](https://developer.android.com/studio) and run the installer.
2. Open Android Studio and choose the **Standard** setup when it asks. Accept the licences and let it finish downloading.

Android Studio is Google's tool for building apps. You only need it for the emulator, and it also brings ADB, the tool Little Taps uses to control the emulator. Little Taps finds ADB by itself if you leave the Android SDK in its usual folder.

## 2. Create a Pixel 8 Pro

Little Taps taps fixed places on the screen, so the emulator must be a **Pixel 8 Pro**. Other phones have a different screen size, and the taps would land in the wrong places.

1. On Android Studio's welcome screen, choose **More Actions > Virtual Device Manager**. If a project is open, choose **View > Tool Windows > Device Manager** instead.
2. Create a new virtual device and pick **Pixel 8 Pro** from the list of phones. Do not pick Pixel 8 or Pixel 8a.
3. Pick a system image that includes **Google Play**. One labelled only "Google APIs" has no Play Store. Little Taps is used with Android 16 (API 36), so choose that if you can. Download it if asked.
4. Leave the other settings as they are and finish.

Button names move around between Android Studio versions, so yours may differ slightly.

## 3. Install Small Wonder

1. In Device Manager, start the Pixel 8 Pro. The first start is slow.
2. In the emulator, open the **Play Store** and sign in with your Google account.
3. Install [Small Wonder](https://play.google.com/store/apps/details?id=com.taidii.diibear.busybees), open it and sign in. The link shows the exact app; Little Taps does not work with other centres' apps.

Keep the emulator upright, and leave Android's font size and display size at their defaults. Changing them moves the buttons.

## 4. Check it in Little Taps

1. With the emulator running, open Little Taps and press **Refresh devices** if it still says **No device ready**. The emulator is usually called `emulator-5554`.
2. In Small Wonder, open the attendance page, or the first activity photo you want to save.
3. Press **Check screen** in Little Taps. It checks the connection, the screen size and that Small Wonder is open.

When the checks pass, you are ready to start a run.

## Next time

Start the Pixel 8 Pro from Device Manager, open Small Wonder, then open Little Taps. If the emulator opens inside Android Studio, keep Android Studio open while you use it.

To start the emulator without Android Studio, run this in PowerShell. It assumes the device is named `Pixel_8_Pro`; the first command lists the names you have.

```powershell
& "$env:LOCALAPPDATA\Android\Sdk\emulator\emulator.exe" -list-avds
& "$env:LOCALAPPDATA\Android\Sdk\emulator\emulator.exe" -avd Pixel_8_Pro
```

## If something goes wrong

**Little Taps says "adb not found".** In Android Studio, open the SDK Manager, go to the **SDK Tools** tab, tick **Android SDK Platform-Tools** and apply. If you installed the Android SDK in a different folder, open **Settings** in Little Taps and enter the full path to `adb.exe` as the **ADB executable**, under **Limits & tools**.

**Little Taps shows no device, but the emulator is running.** Wait until the Android home screen appears, then press **Refresh devices**. If that does not help, close the emulator and start it again.

**The device is offline.** Restart the emulator, then refresh.

**The emulator does not start, or is extremely slow.** It needs your PC's virtualization feature.

1. Open the Start menu, type "Turn Windows features on or off" and open it.
2. Tick **Windows Hypervisor Platform**, press **OK** and restart the PC.
3. Check it in PowerShell. It should say that WHPX is installed and usable:

   ```powershell
   & "$env:LOCALAPPDATA\Android\Sdk\emulator\emulator.exe" -accel-check
   ```

If it still is not usable, virtualization may be turned off in the PC's BIOS, where it is called VT-x on Intel and SVM on AMD. The PC maker's support site explains how to turn it on.

**Check screen reports the wrong screen size.** The emulator is not a Pixel 8 Pro. The expected size is 1344x2992. Create a new one as in step 2.

**There is no Play Store in the emulator.** Its system image does not include Google Play. Create the device again as in step 2 and pick one that does.
