# SongFrog USB for Mac

[Download SongFrog USB](https://github.com/FicusFicusov/songfrog-hiby/releases/latest/download/SongFrog-USB-macOS-Universal.zip) for macOS 13 or later on Apple silicon or Intel.

Play music from the microSD card in your HiBy R3 II 2025 on your Mac. You need CompásOS, a card set up for SongFrog, and a USB data cable. Bluetooth and Wi-Fi can stay off.

## Connect

1. On your Mac, open **SongFrog USB**. If the frog is already in the menu bar, skip this step.
2. On your HiBy, leave CompásOS open. Connect the cable to your Mac.
3. Choose **USB Storage** on the player. If ADB is already on, leave it on instead.
4. When the library opens in your browser, choose an album and press **Play album**.

You don’t need to open SongFrog on the player or copy a link. For **USB Storage**, turn off ADB first. Allow access to the drive on the Mac if asked. While the drive is mounted, the Mac uses the card.

With **ADB**, the player reads the card. It won’t appear in Finder. Turn on ADB in **Settings → System → Advanced** in CompásOS. Connect only one USB debugging device. The Mac needs Android SDK Platform-Tools in the standard Android Studio SDK location or installed through Homebrew. Use USB debugging only on a trusted Mac. Turn it off when you’re done.

### If SongFrog is already open on your HiBy

- If you see **USB**, tap it and choose **Return to CompásOS**. With ADB, SongFrog USB can take over automatically when the player is waiting for Bluetooth or has no paired devices. It won’t interrupt an active Bluetooth connection.
- On earlier versions, tap **×** and press Power once to confirm. Leave CompásOS open. SongFrog USB checks again automatically.

### Next time

Use the frog in the Mac menu bar to see the connection status or choose **Open SongFrog in Browser**. **Open at Login** starts the Mac app quietly. **Open Library When HiBy Connects** opens a browser tab when SongFrog detects your player. A tab that’s still connected to the app checks for the library itself. Music starts when you press Play.

If you quit the Mac app, open it again before connecting the player. If your browser can’t reach the app, click **Open SongFrog USB** or use the menu bar. Each time the Mac app restarts, it creates a private address. You don’t need to save it.

## Your music

The Mac uses the same music folders as your iPhone. It plays the original files in formats supported by your browser. SongFrog USB leaves tracks and covers unchanged. Likes and listening time use the SongFrog data folder on the card. Reopen the library on your phone to see changes. If the data folder is unavailable, the library opens read-only. Playback position and the queue stay in the browser.

## Disconnect

On the library home screen, click **HiBy · USB**, then **Disconnect**. This pauses playback and waits for pending saves. In USB Storage mode, eject the drive in Finder before unplugging. In ADB mode, wait for the confirmation before unplugging. To resume without unplugging, click **Connect again**.

If the connection drops, reconnect the cable. Keep the Mac app running. Never initialize or format the card to fix a connection problem.

## Build and test locally

Run `tools/macusb/build.sh` from the repository root on macOS with Go 1.26 and Xcode Command Line Tools. The result is an ad hoc signed app for the build Mac’s architecture in `build/SongFrog USB.app`. It includes a small native launcher, a loopback web server and a Linux MIPS helper. The helper is loaded into temporary memory over USB, listens on the player’s loopback interface, and exits when the Mac releases it or heartbeats stop. It does not replace the installed app.

Run `go test ./...` on macOS to check library selection, media requests, shared storage and session isolation. For local testing, the bundled `Contents/MacOS/bridge` executable prints the private address to open and accepts `-card /path/to/test-card` or `-adb /absolute/path/to/adb`. Stop it with Control-C. USB debugging should be used only on a trusted computer.
