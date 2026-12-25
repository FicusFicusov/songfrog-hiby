# SongFrog USB

Open your HiBy library in a browser over a USB data cable. Bluetooth and Wi-Fi can stay off. Use a HiBy R3 II 2025 running CompásOS with SongFrog installed on the microSD card.

[Windows x64](https://github.com/FicusFicusov/songfrog-hiby/releases/latest/download/SongFrog-USB-Windows-x64.zip) · [Windows ARM64](https://github.com/FicusFicusov/songfrog-hiby/releases/latest/download/SongFrog-USB-Windows-ARM64.zip) · [Linux x64](https://github.com/FicusFicusov/songfrog-hiby/releases/latest/download/SongFrog-USB-Linux-x64.tar.gz) · [Linux ARM64](https://github.com/FicusFicusov/songfrog-hiby/releases/latest/download/SongFrog-USB-Linux-ARM64.tar.gz)

## Open the app

- **Windows** · Extract the ZIP and keep the .exe on your computer. Double-click it. Look for the frog beside the clock, including under hidden icons. Click the frog to open the library. Right-click it to change **Open Library When HiBy Connects**, turn on **Open at sign-in** or quit. Keep the file in place if you turn on automatic startup.
- **Linux** · Extract the archive for your processor. Run the executable from a desktop session with a default browser and xdg-open. To start quietly when you sign in, add the executable with the `--background` option to your desktop’s startup applications. A normal launch exits shortly after you close the library.
- **Mac** · Open [SongFrog USB for Mac](../macusb/README.md). You can change both startup options from the frog in the menu bar.

These are local preview builds. Windows and Linux packages are unsigned. Use a build from a source you trust.

## Connect the cable

1. Leave CompásOS open on your HiBy. If you already opened SongFrog on the player, choose **USB → Return to CompásOS**. On older versions, tap **×** and press Power once.
2. Connect the HiBy to your computer. Choose **USB Storage** and allow access to the drive if asked. On Linux, open the drive in your file manager to mount it.
3. Choose an album in your browser and click **Play album**. If your library tab is already open, it checks for the player automatically. There’s no address to copy.

If ADB is already on, you can leave it on. The HiBy reads the card over the cable and the drive won’t appear on your computer. For this option, install Android SDK Platform-Tools and make sure your account can use the USB device. SongFrog checks the default Android Studio SDK directory and your PATH on Windows and Linux. Connect only one USB debugging device. Use ADB only on a trusted computer. To switch to USB Storage, turn off ADB and reconnect the cable.

## Finish listening

On the library home screen, click **HiBy · USB** and then **Disconnect**. Wait for confirmation. In USB Storage mode, eject the drive before unplugging. In ADB mode, unplug after the confirmation. Choose **Connect again** to resume without unplugging.

The browser plays supported original files. SongFrog leaves your tracks and artwork unchanged. Likes and listening time go to the same folder on the card as Bluetooth sessions. Reopen your library on the other device to see changes. A read-only library still lets you play music. The queue and playback position stay in your browser.

## Build

Use the Go version in go.mod. Install `github.com/tc-hib/go-winres@v0.3.3` with go install, then run `sh tools/desktop/build.sh` at the project root. Set WINRES to the executable path if needed. Outputs in build/desktop include the temporary HiBy helper. For macOS use tools/macusb/build.sh.
