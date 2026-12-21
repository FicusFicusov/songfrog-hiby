.PHONY: device test preview
device:
	sh codec/build.sh
	sh codec/build-aptx.sh
	mkdir -p build/songfrog build/SongFrog-Music
	CGO_ENABLED=0 GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -buildvcs=false -trimpath -ldflags="-s -w -X main.aptxDigest=$$(shasum -a 256 build/songfrog/stream-aptx | cut -d ' ' -f1) -X main.aptxModule=$$(base64 <build/codec/aptx.wasm |tr -d '\n') -X main.relayDigest=$$(shasum -a 256 build/songfrog/stream-aac | cut -d ' ' -f1)" -o build/songfrog/songfrog .
	cp compas/app.json build/songfrog/app.json
	cp docs/frog.png build/songfrog/frog.png
	cp docs/demo/01.mp3 'build/SongFrog-Music/Short Waves - Waterline.mp3'

test:
	go test -count=1 -timeout 1m ./...

preview:
	SONGFROG_PREVIEW=1 go test -v -run '^TestBrowser$$' -count=1 .

.PHONY: site
site: device
	node tools/site.mjs

.PHONY: test-aptx
# After make device, exercise the actual WebAssembly module with generated PCM.
test-aptx:
	$(CC) -std=c11 -fwrapv -O2 -Icodec/open codec/peak_test.c codec/encode.c -o build/codec/peak-test
	sh codec/build-aptx.sh --reference
	node tools/peak-test.mjs

.PHONY: package
package: site
	go run ./tools/package
