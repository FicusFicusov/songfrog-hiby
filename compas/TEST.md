# SongFrog on a HiBy R3 II 2025

You need **CompásOS 1.6.5** with **More → External apps**, a microSD card, a paired iPhone and a cellular plan that supports Personal Hotspot. The external app runs with full device access. Use a build you trust and back up irreplaceable files before changing a card.

SongFrog leaves the installed system in place. If you have stock HiByOS, this package cannot start there. Never rename these files to a firmware update or install them through System Update.

## Update on the HiBy over Wi-Fi

With SongFrog 0.2.17 or later, use the player for future updates. Earlier versions need the computer installer once.

1. Exit SongFrog and connect to Wi-Fi in CompásOS. Check the date and time. Keep the player charged.
2. Open **More → External apps → SongFrog**. Tap **Updates** before connecting your iPhone.
3. If a new version is available, check its version and size. Tap **Install update**. You can cancel while the file downloads. Leave the card in place and the HiBy on until installation finishes.
4. Tap **Return to CompásOS**. Reopen SongFrog and tap **Run** if asked. Tap **Updates** to check the installed version.

SongFrog checks the release signature, player model and download before replacing its five app files. It keeps music, folder settings, likes and listening history. If the check fails, keep using the installed version. Check Wi-Fi, free space and the clock before trying again. The manual method below also works offline with an existing ZIP.

## Install or update from a computer

1. Quit SongFrog, shut down the HiBy and put the card in a reader.
2. Open [Install on HiBy](https://ficusficusov.github.io/songfrog-hiby/install/) or the standalone **Install-SongFrog.html** in desktop Chrome or Edge. Click **Choose microSD card**. Select the top level of the card.
3. Verify the card name and music selection, then click **Install SongFrog** or **Update SongFrog**. You can cancel before writing. The installer checks each file, writes only the app folder and verifies the result. It stops if it encounters unfamiliar app files.
4. Wait for **All app files verified**. Eject the card safely. Put it in the powered-off player and start the HiBy.

The installer uses the [File System Access API](https://developer.chrome.com/docs/capabilities/web-apis/file-system-access). On a fresh installation SongFrog looks for music across the card. An existing folder selection is preserved. If your browser cannot grant access to the card, use the manual method.

## Install manually from the device ZIP

Download the [device ZIP](https://github.com/FicusFicusov/songfrog-hiby/releases/latest/download/SongFrog-CompasOS-R3II-2025.zip) and extract it. On a fresh card, create the hidden folder `.apps` if needed. Copy the entire `songfrog` folder into `.apps` at the top level. In Finder, press Command-Shift-Period to show hidden folders. Keep the executable filenames exactly as supplied. The folder layout is below.

```text
.apps/
  songfrog/
    app.json
    frog.png
    songfrog
    stream-aac
    stream-aptx
```

Choose one library mode.

- **Existing collection** — Copy the supplied `library-mode.txt` into `.apps/songfrog/`. It contains `all-music-v1`. SongFrog reads visible music on the card and skips the separate sample folder.
- **Selected folders** — Leave `library-mode.txt` out. Create a plain UTF-8 file called `.apps/songfrog/folders.txt`. Enter one exact top-level folder name per line, without slashes. SongFrog also reads its subfolders.
- **Sample only** — Leave both setting files out. Copy the included `SongFrog-Music` folder to the top level of the card. The sample is optional if you already have music there.

The automatic setting takes priority over a folder list. For a manual update, keep your settings and the card’s `.apps-data` folder. Replace only the five app files shown above. Leave existing music folders untouched. Eject safely before putting the card back in the powered-off HiBy.

## Connect and save the icon

1. Pair the HiBy with your iPhone using Bluetooth. Connect the headphones to the iPhone.
2. Enable cellular data and **Settings → Personal Hotspot → Allow Others to Join**. If asked, choose **Bluetooth and USB Only**. Wi-Fi can stay off.
3. On the HiBy open **More → External apps → SongFrog**. Tap the phone you want. A coral checkmark marks your choice. Tap **Connect**.
4. Scan the code with Camera. Wait for the album covers in Safari. Choose **Share → Add to Home Screen** and enable **Open as Web App** if shown. Tap **Add**.
5. Open the frog icon. Swipe across the albums in artist order or tap **All albums** to sort the list and filter by **Liked** or **Unplayed**. Tap the center cover to choose a song or press **Play album**. Tap the bottom player to seek, view the queue or watch the frog turn. Drag across the pond to hold a view. The frog starts turning again after a short pause while music plays. Reduce Motion keeps automatic rotation off.

For later sessions, start the hotspot and connect SongFrog on the HiBy before opening the icon. The saved link is specific to the card and paired phone. Keep it private. If the icon stops working after an address change, open the QR code again and save the working page.

## On the HiBy

- The phone list shows up to two names at once. Use the arrows for more. Previous and Next also select a phone. A brief press of Play/Pause connects or retries.
- **Cancel** stops a connection attempt. **Try again** keeps the same phone. **‹ Phones** returns to the list with your selection intact.
- A button responds when you lift your finger inside it. Slide off to cancel. Tapping the artwork does nothing.
- On the phone list or an error screen, the display sleeps after a minute. Press Power briefly to wake it.
- If the HiBy has no paired phone or Bluetooth is off, tap **×**, press Power to confirm, then check the HiBy’s Bluetooth settings.

## While music plays

| Action | Result |
| --- | --- |
| Start listening | The HiBy shows a five-second countdown and turns its display off. Audio runs on the iPhone. On a compatible iPhone, **Now playing** shows aptX at 384 kbps for stereo FLAC. Tap the bitrate when it appears in coral to switch formats. Expect 448 kbps for stereo AAC and 224 kbps for mono. At 32 kHz, expect 352 and 176 kbps respectively. |
| Tap **Show QR code** during the countdown | The QR code returns for another 30 seconds. |
| Tap **Screen off** on the QR screen | The display sleeps. SongFrog keeps running. |
| Press Power briefly | The HiBy display turns off or wakes up. |
| Tap **×** or hold Play/Pause for two seconds | A confirmation appears, even from a dark screen. |
| Press Power at the prompt | SongFrog closes and streaming stops. |
| Tap **Cancel** at the prompt or wait ten seconds | SongFrog stays open. |

## Likes and cover art

Open **Liked songs** for the combined list. **HiByOS** shows imported favorites. **CompásOS** shows songs imported with four or five stars. Reopen SongFrog after rating a track. Removing a heart changes only SongFrog.

Open an album or start playback to see **Find cover** when an image is missing. Choose a photo or allow automatic search on this phone. Search sends the artist and album title to MusicBrainz. The phone retrieves artwork from Cover Art Archive. If several covers match, tap one. You can close the panel without saving.

**Save to HiBy** embeds the picture in the tracks of a tagged FLAC album with no existing artwork. Keep the player charged, leave the card in place and keep SongFrog open until the save finishes. Allow enough free space for the largest track and its cover.

SongFrog writes one temporary file at a time. It checks the audio, existing metadata and new image byte for byte before replacing each original. This leaves no permanent backup. A failure can leave earlier tracks updated and later tracks unchanged. Retry with the same cover. Reopen the album in CompásOS to see it. For other formats, **Save cover** stores the picture in the phone’s browser when local storage is available.

## If something goes wrong

| Symptom | What to try |
| --- | --- |
| Stuck on Opening your library | Wait for **Try again** and tap it. If the page still fails, check Personal Hotspot and open the code in Safari. |
| No albums | Check the library mode and top-level folder names. Reopen SongFrog after adding music. The limit is 5,000 tracks. |
| Missing artwork | Open the album and tap **Find cover**. If online search is unavailable, tap **Choose a photo** or place `cover.jpg` in the album folder. |
| No phone or Bluetooth network | On your iPhone, turn on Bluetooth and Cellular Data. Open Personal Hotspot and turn on Allow Others to Join. Tap Try again on the player. |
| Lost connection or expired address | Tap **Try again** on the HiBy. When the code appears, open the icon on your iPhone. Scan the code if needed. |
| Playback stops | Check the iPhone audio output and Bluetooth connection. Tap Play to retry. A web app can be interrupted or unloaded by iOS. |
| Playback stops after locking your iPhone | Open **Now playing** and tap Play to resume. Check that the format you chose is still selected. |
| A gap between tracks | Play an album in order. The continuous stream requires compatible FLAC tracks. Direct MP3, M4A, AAC and WAV playback depends on Safari. |

SongFrog skips hidden folders and symbolic links. Opening the app rebuilds the index. The first scan sets the baseline for **Added this week**. Likes, album dates, private link data and network address hints live in the app data folder. The iPhone stores playback positions locally. No music goes to the installer or a cloud service.

This software is based in part on the work of the Independent JPEG Group. Third-party notices are included in `licenses/`.

The [complete FDK AAC 2.0.3 source](https://codeload.github.com/mstorsjo/fdk-aac/tar.gz/refs/tags/v2.0.3) is available free of charge. See FDK-AAC.txt in the included licenses.
