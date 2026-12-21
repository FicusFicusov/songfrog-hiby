// Keys are created once, outside the checkout. Only the public key is distributed.
import { generateKeyPairSync, sign, createHash, createPublicKey, createPrivateKey } from 'node:crypto';
import { readFileSync, writeFileSync, realpathSync, existsSync } from 'node:fs';
import { resolve, dirname, basename, sep } from 'node:path';

const keyPath = process.env.SONGFROG_SIGNING_KEY;
if (!keyPath || realpathSync(dirname(keyPath)).startsWith(realpathSync('.') + sep) ||
    realpathSync(dirname(keyPath)) === realpathSync('.')) {
  throw Error('Choose a SONGFROG_SIGNING_KEY path outside the checkout.');
}
const publicPath = 'update/key.pub';
function pub(key) {
  return Buffer.from(createPublicKey(key).export({ format:'jwk' }).x, 'base64url').toString('hex');
}
if (process.argv[2] === '--init') {
  if (existsSync(publicPath)) throw Error('A release key already exists.');
  const {privateKey} = generateKeyPairSync('ed25519');
  writeFileSync(keyPath, privateKey.export({format:'pem', type:'pkcs8'}), {flag:'wx', mode:0o600});
  writeFileSync(publicPath, pub(privateKey) + '\n', {flag:'wx'});
} else {
  const key = createPrivateKey(readFileSync(keyPath));
  if (pub(key) !== readFileSync(publicPath, 'utf8').trim()) throw Error('Wrong signing key.');
  const file = process.argv[2];
  if (!file || basename(file) !== 'SongFrog-CompasOS-R3II-2025.zip') throw Error('Expected the device ZIP.');
  const bytes = readFileSync(file);
  const app = JSON.parse(readFileSync('compas/app.json'));
  const payload = Buffer.from(JSON.stringify({app:app.id, board:app.boards[0], version:app.version,
    bytes:bytes.length, sha256:createHash('sha256').update(bytes).digest('hex')}));
  const envelope = {payload:payload.toString('base64'),signature:sign(null,payload,key).toString('base64')};
  writeFileSync(resolve(dirname(file),'SongFrog-update.json'), JSON.stringify(envelope)+'\n');
}
