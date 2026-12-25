# SongFrog

**Your own free streaming service.** Keep your AirPods connected to your iPhone. Stream your music from your HiBy to your phone over Bluetooth.

[Install on HiBy](https://ficusficusov.github.io/songfrog-hiby/install/) · [Try in browser](https://ficusficusov.github.io/songfrog-hiby/demo/) · [How to connect](https://ficusficusov.github.io/songfrog-hiby/#connect) · [Latest release](https://github.com/FicusFicusov/songfrog-hiby/releases/latest)

[Explore your library](https://ficusficusov.github.io/songfrog-hiby/#explore) with album covers, daily mixes, artist pages and liked songs. Your files stay on the microSD card.

SongFrog runs on a **HiBy R3 II 2025 with CompásOS 1.6.5**. The player acts as your music server. Safari on your iPhone plays the music through your AirPods or other headphones. You can keep using cellular data on your phone. The device build is experimental.

<img src="preview.png" width="740" alt="Seven album covers with Waterline in the center. On the listening screen, a pixel frog holds a spinning record with the album artwork.">

## Listen today

**Use your music** with the [installation guide](compas/TEST.md). The desktop installer writes the app to its own folder on a microSD card. It keeps existing songs, folder selections and likes in place. The player must already have **More → External apps**. No firmware image is included.

1. Pair your HiBy with your iPhone over Bluetooth. Keep your headphones connected to the iPhone. You can stream without cellular data or Personal Hotspot.
2. On your HiBy, open **More → External apps → SongFrog**. Tap **Run** if prompted. If you see a list of devices, select yours. If SongFrog is waiting for your phone, open **Settings → Bluetooth** on your iPhone and tap the player name shown on the HiBy. Scan the QR code with your iPhone camera.
3. Once the albums appear in Safari, choose **Share → Add to Home Screen**. Enable **Open as Web App** if shown. [Apple’s guide](https://support.apple.com/guide/iphone/open-as-web-app-iphea86e5236/ios) shows where to find the option.
4. Next time, start SongFrog on your HiBy and tap the saved icon on your iPhone. If your HiBy isn’t connected, open **Control Center**. Expand the network controls if needed. Touch and hold **Bluetooth**, then tap the name shown on your HiBy. SongFrog checks for your library automatically. Keep SongFrog open on your HiBy while you listen.

SongFrog waits for the last device you used. Tap **Change device** to choose another paired device. If your iPhone shows the player as connected but you see no QR code, follow the [connection steps](compas/TEST.md#if-something-goes-wrong).

**[Try in browser](https://ficusficusov.github.io/songfrog-hiby/demo/)**

You can play nine tracks across seven sample albums without a HiBy. If you’ve downloaded the project, open [docs/index.html](docs/index.html) in your browser.

Drag the record sleeves to browse. Tap the center cover to see the songs. Open the mini player to watch the frog spin with the record. Drag to hold a view, or tap **Album cover** to see the full artwork. Pause or enable Reduce Motion to stop the spin.

## Listen on a computer over USB

Download [SongFrog USB](https://github.com/FicusFicusov/songfrog-hiby/releases/latest) for [macOS](tools/macusb/README.md) or try the [Windows and Linux builds](tools/desktop/README.md). Leave CompásOS open on your HiBy, connect the USB data cable and choose **USB Storage** or leave ADB on. Your library opens in your browser. Bluetooth can stay off. The computer plays the original files. Likes and listening time stay on the card.

Bluetooth streaming uses a local Bluetooth network (PAN). We’ve tested this with an iPhone. Other devices need to join that network and play the stream in a compatible browser. Pairing alone doesn’t confirm support.

## Update over Wi-Fi

From SongFrog 0.2.17 onward, connect your HiBy to Wi-Fi with internet access in CompásOS. Open SongFrog, tap **Updates** before connecting another device and select **Install update** when offered. Reopen the app after installation and tap **Run** if prompted. Earlier releases need one [computer install](compas/TEST.md). Wi-Fi is only needed for this update method. Music still streams over Bluetooth.

## Find a record

Swipe through covers in artist order. Albums by the same artist appear in title order. Open **All albums** above the covers for a list. Tap the sort menu to switch between artist, album title, release year and recently added. Year and date show the newest first. Records already on the card at the first scan have no known arrival date.

- **All** includes the whole library.
- **Liked** includes albums with at least one liked song.
- **Unplayed** includes albums you haven’t started in this browser. Browsing a record leaves it here. The first song you play takes it off the list. The filter uses the listening history still available on this phone and remembers new plays locally.

Tap a record to see its songs. Back returns to the same filter and scroll position. The list order stays separate from the carousel.

## Explore an artist

Tap an artist in **Now playing**, below a record cover or in **Search**. Tap the album title in **Now playing** to see that record. Back returns to the previous screen without changing your queue.

- **Your top artists** ranks artists by listening time over the last three months. **Recent artists** uses resume positions until SongFrog has measured listening time. The demo keeps its counters only while the page is open.
- **Play all** queues all of the artist’s songs on this card. The filters below **Songs** apply to the list only. Tap a song in a filtered list to play from that point in the list. **Liked** includes likes from any date. **Unplayed** means no listening time was recorded for the song in the last three months.
- **Your top songs** shows up to three songs by listening time. The total covers all songs by this artist, including shared credits. A collaboration can appear on more than one artist page. Before there is a ranking, **Today’s mix** picks a song from each of up to five albums.

SongFrog counts time as the audio plays. Pauses, buffering and jumps across a song add no time. The phone sends small updates to the HiBy about once a minute and on pause, track changes and leaving the page. If the connection drops and the app closes, the last unsent time may be lost.

The HiBy saves daily totals by song in monthly files in the app data folder on the card. These files remain for longer listening summaries. The home screen uses the last three months of the current library, based on the phone’s local date. All phones you connect to this card share its stats. Clearing browser data leaves the card totals intact.

## What happens while you listen

- **The screen sleeps.** Five seconds after Safari starts playback, the HiBy turns off its display. Tap **Show QR code** during the countdown for another 30 seconds. A short Power press wakes the display or turns it off. To quit, tap **×** or hold Play/Pause for two seconds, then press Power at the prompt. Tap **Cancel** to stay.
- **Turn off your HiBy.** Hold Power for about a second, then release it. Choose **Power off** or press Power again. The prompt closes after ten seconds. [Battery and idle settings](compas/TEST.md#on-the-hiby) explain when SongFrog hands control back to CompásOS.
- **Albums stay together.** Tracks play in disc and track order. SongFrog groups guest appearances with the main artist when the album title, folder, credits and track numbers agree. Your tags stay intact. With compatible FLAC files, one encoder carries the audio across track boundaries. Large jumps start a new stream at the requested position. Seeking can take a moment.
- **Your library updates on launch.** SongFrog reads the card and uses embedded tags and artwork when available. The first scan sets a baseline. Albums added later appear in **Added this week** for seven days. When you return to a saved tab, it checks for library and app updates. If music is playing, pause to refresh. Likes, listening history, genre and artist help select records from your own shelves.
- **Playback has priority.** A jump beyond the buffered audio may take a few seconds while the iPhone loads more music. The browser pauses animation and cover requests while hidden. The same audio element keeps playing and exposes system controls where supported. If iOS unloads the app, open the icon and tap Play to resume from the last saved position. iOS can interrupt or stop web audio.
- **Storage stays small.** The player holds two recent AAC segments in memory. No converted collection is written to the card. The interface draws up to seven album sleeves and keeps a working set of 20 cover images. The card stores small files for album dates, likes, listening totals and the private link. Browser storage holds recent positions and the current queue.

## Likes and missing covers

Open **Liked songs** to see **All**, **HiByOS** and **CompásOS**. SongFrog imports matching HiByOS favorites and four or five star ratings from CompásOS when it starts. A song can appear in both filters and still play once in All. Removing a heart in SongFrog survives the next scan. It leaves the source lists unchanged.

SongFrog caches up to 4 MiB of compressed thumbnails in the browser. Artwork has a version independent of the album’s position. Browsers may clear storage, and the Home Screen app can have a separate cache.

Open or play a record without artwork to see **Find cover**. Choose a photo or enable automatic search. The phone uses the artist and album title to search [MusicBrainz](https://musicbrainz.org/) and requests matching artwork from [Cover Art Archive](https://coverartarchive.org/). Listening and browsing require no online lookup. The player sends no music, library list or private link to either service. The browser remembers up to 32 successful release matches for a week. A locally cached suggestion, when available, can be previewed even if the catalog is busy. Only your explicit choice saves artwork.

**Save to HiBy** writes the selected image to eligible FLAC files. See the [guide](compas/TEST.md) for the file checks and storage requirements.

## Limits and checks

The HiBy creates a local network over Bluetooth for the selected phone. It provides a private link to your library without routing internet traffic. Keep the QR code and link private. Open the saved icon once while connected so Safari can save the startup screen. If Safari clears its cache, reconnect to your HiBy before opening the icon again.

A physical R3 II 2025 delivered music to an iPhone over Bluetooth while cellular browsing remained available. The streaming path has also been checked with desktop WebKit using audio from a real HiBy over USB. Tests cover seeking beyond the buffered range, switching tracks within a stream, restoring likes and recovering a saved queue. Test long listening sessions, the Home Screen icon, lock screen playback and switching networks on your iOS version before relying on them.

SongFrog tries aptX first when you play a stereo FLAC file on a compatible phone. The HiBy streams aptX at 48 kHz and 384 kbps. Your phone decodes it locally and passes the samples to the system audio player. SongFrog shows the format your phone receives from the HiBy. Your headphones may use a different format.

When both formats are available, tap the coral bitrate in **Now playing** to switch between aptX and AAC. Playback may pause briefly while the new stream loads. SongFrog saves your choice in this browser. If the connection drops, SongFrog tries to resume aptX without changing your selection. If playback stops, tap Play to retry at the same position.

The encoder checks how the four bands will sound when recombined. At a peak outside the 24-bit range, it tries other standard aptX rounding choices. It accepts a change only if the trial window fits and its squared error falls. Both channels share short, local peak protection during resampling and before playback. The decoder keeps the final synthesis result wide, checks two interpolation filters at up to 16× and looks ahead 3 ms across network packets. There is no track-wide volume change. This check ends at the samples sent to the system audio player.

The aptX trial requires WebAssembly and Media Source support for Apple Lossless in MP4 on iPhone or FLAC in MP4 on other compatible browsers. The phone buffers up to about 18 seconds of decoded audio ahead of playback and uses less memory when needed. It sends short playback diagnostics to your HiBy for the current app session. These contain event names, timing and visibility only. The original files stay on the HiBy.

AAC conversion supports mono and stereo at 32, 44.1, 48, 88.2, 96, 176.4 and 192 kHz. SongFrog uses FDK AAC-LC at 448 kbps for stereo and 224 kbps for mono. At 32 kHz the respective rates are 352 and 176 kbps. A fixed 0.5 dB of headroom helps avoid clipping on loud recordings. The same gain applies to the whole album. No equalizer, compressor or noise gate is applied. Now Playing shows the encoder’s target rate. For AAC, a 256 KiB pipe on the HiBy lets the encoder run ahead while the phone fetches audio. MP3 files play directly.

When you seek beyond the buffer, SongFrog starts streaming from the new position. If you seek again while waiting, the latest position takes priority. The continuous AAC stream skips some padding without changing the decoded audio. AAC uses HLS for normal starts, short endings and recovery. Continuous playback uses up to 128 sequential FLAC tracks of the same source sample rate and channel count, subject to a stream duration limit. Shuffle, mixed formats and incompatible tracks may introduce gaps. Direct playback of high-bitrate files can exceed Bluetooth throughput.

## Build and share

Use Go 1.26, Make, Zig 0.13, curl, tar, shasum and Node.js. The first build downloads pinned dependencies. Run commands from the project root.

| Command | Result |
| --- | --- |
| `make test` | Checks the controls, cards, metadata, likes, stream timelines, local names and simulated Bluetooth sessions. |
| `make preview` | Opens a four-minute test server on the local computer and prints its address. |
| `make device` | Builds three static MIPS executables, embeds the WebAssembly decoder and creates a CompásOS app folder in `build/songfrog`. |
| `make site` | Builds the demo and installer in `build/site` and a self-contained installer in `build/Install-SongFrog.html`. |

For GitHub Pages, deploy **the contents of `build/site`** as a static site. The home page lives at the root, the demo at `demo/` and the installer at `install/`. The source folder `docs/` alone contains the demo and installer interface but lacks the device binaries. The public demo uses its own samples. The physical player serves the interface and the listener’s catalog together in one compressed response. Artwork and audio load separately.

## Publishing an update

1. Keep the version in `compas/app.json`, the site, installer and manifest in sync. Retain the previous verified app hashes for computer upgrades.
2. Run `make test` and `make package`. The latter builds the site and the ZIP. The device ZIP includes the installation guide, license notices, sample and checksums.
3. The maintainer runs `node tools/sign-release.mjs build/SongFrog-CompasOS-R3II-2025.zip` with `SONGFROG_SIGNING_KEY` pointing to the existing private key **outside the checkout**. Never include that key in the release.
4. Publish a stable GitHub release tagged `vX.Y.Z` with `SongFrog-CompasOS-R3II-2025.zip`, `SongFrog-update.json` and `Install-SongFrog.html` from `build/`. Mark it latest. Deploy the matching site. Verify the downloaded ZIP against the build.

The device authenticates the update metadata with the embedded Ed25519 public key, checks the version, board, size and SHA-256 hash, then stages the five files on the card. It replaces the executable last. A subsequent launch checks the other files and recovers interrupted replacements. Forks need their own release endpoint and key pair. Changing either requires a new trusted initial installation.

## Inside the project

| Files | Role |
| --- | --- |
| `web/`, `tools/pages.mjs` | Public site, links and interactive music samples. |
| `update.go`, `update_panel.go`, `update/` | On-device Wi-Fi updates, screens, public key and public CA roots. |
| `docs/player.js`, `docs/pond.js`, `docs/style.css` | Navigation, playback, streaming, animation and a 3D model projected onto a pixel grid. |
| `card.go`, `library.go`, `page.go`, `records.go`, `grouping.go`, `covers.go` | Library selection, playback, metadata and thumbnails. |
| `aptx.go`, `codec/aptx.c`, `codec/encode.c`, `codec/unpack.c`, `docs/aptx.js` | Stereo aptX encoding, on-phone decoding and lossless framing for native audio playback. |
| `stream.go`, `flow.go`, `transfer.go`, `codec/` | Continuous FLAC decoding, filtered downsampling, AAC encoding, progressive playback and [packed HLS audio](https://www.rfc-editor.org/rfc/rfc8216#section-3.4). |
| `artversion.go`, `embed.go`, `favorites.go`, `likes.go` | Versioned artwork, verified FLAC updates and liked songs. |
| `direct_linux.go`, `profile_linux.go`, `direct.go`, `pan.go`, `home.go` | Bluetooth connection, private network, per-phone links and local name resolution. |
| `controls.go`, `panel.go`, `display_linux.go`, `touch.go`, `buttons.go`, `screen.go` | On-screen controls, physical keys, screen power, connection, retry, countdown and exit. |
| `licenses/`, `docs/InterTight-OFL.txt` | Third-party notices and licenses. |

Run `make test-aptx` after `make device` with a host C compiler and Node.js to check peak handling, short tails, split packets and decoder resets using synthetic stereo audio.

The aptX encoder and decoder use [libopenaptx 0.2.1](codec/open/) under [GPL v3 or later](licenses/openaptx/COPYING). See [upstream notes](licenses/openaptx/README) and [build instructions](codec/build-aptx.sh).

This software is based in part on the work of the Independent JPEG Group.

The [complete FDK AAC 2.0.3 source](https://codeload.github.com/mstorsjo/fdk-aac/tar.gz/refs/tags/v2.0.3) is available free of charge. See the [license](licenses/FDK-AAC.txt).
