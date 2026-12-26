package crypto

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex.DecodeString: %v", err)
	}
	return b
}

func mustB64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("base64.DecodeString: %v", err)
	}
	return b
}

// TestXAES256GCMC2SPVectors verifies both official C2SP XAES-256-GCM test
// vectors exercising both CMAC subkey doubling branches.
func TestXAES256GCMC2SPVectors(t *testing.T) {
	nonce := []byte("ABCDEFGHIJKLMNOPQRSTUVWX")
	plain := []byte("XAES-256-GCM")
	cases := []struct {
		keyByte byte
		aad     []byte
		wantHex string
	}{
		{0x01, nil, "ce546ef63c9cc60765923609b33a9a1974e96e52daf2fcf7075e2271"},
		{0x03, []byte("c2sp.org/XAES-256-GCM"), "986ec1832593df5443a179437fd083bf3fdb41abd740a21f71eb769d"},
	}
	for _, tc := range cases {
		key := bytes.Repeat([]byte{tc.keyByte}, 32)
		got, err := xaes256GCMEncrypt(key, nonce, plain, tc.aad)
		if err != nil {
			t.Fatalf("xaes256GCMEncrypt: %v", err)
		}
		if want := mustHex(t, tc.wantHex); !bytes.Equal(got, want) {
			t.Fatalf("xaes256GCMEncrypt = %x, want %x", got, want)
		}
		dec, err := xaes256GCMDecrypt(key, nonce, got, tc.aad)
		if err != nil {
			t.Fatalf("xaes256GCMDecrypt: %v", err)
		}
		if !bytes.Equal(dec, plain) {
			t.Fatalf("xaes256GCMDecrypt = %q, want %q", dec, plain)
		}
	}
}

// TestAES256CBCHMACAEADVector verifies the frozen Bitwarden SDK vector for
// AES-256-CBC-HMAC-SHA256-AEAD (-70011) and its Type 7 COSE EncStrings.
func TestAES256CBCHMACAEADVector(t *testing.T) {
	key := make([]byte, 64)
	for i := range key {
		key[i] = byte(i)
	}
	iv := make([]byte, 16)
	for i := range iv {
		iv[i] = byte(i)
	}
	wantPlain := []byte("Bitwarden SDK test vector")
	aad := []byte("Bitwarden SDK test vector associated data")
	frozenCT := []byte{
		111, 16, 33, 143, 207, 253, 106, 89, 58, 52, 145, 240, 140, 213, 149, 83, 168, 188, 122,
		57, 130, 28, 35, 182, 114, 227, 215, 250, 175, 182, 169, 102, 33, 159, 62, 224, 104, 214,
		248, 153, 248, 63, 219, 206, 228, 17, 93, 110, 14, 150, 81, 139, 74, 235, 115, 206, 113,
		115, 220, 197, 18, 206, 252, 198,
	}
	gotCT, err := aes256CBCHMACAEADEncrypt(key, iv, wantPlain, aad)
	if err != nil {
		t.Fatalf("aes256CBCHMACAEADEncrypt: %v", err)
	}
	if !bytes.Equal(gotCT, frozenCT) {
		t.Fatalf("ciphertext mismatch: got %v, want %v", gotCT, frozenCT)
	}
	gotPlain, err := aes256CBCHMACAEADDecrypt(key, iv, frozenCT, aad)
	if err != nil {
		t.Fatalf("aes256CBCHMACAEADDecrypt: %v", err)
	}
	if !bytes.Equal(gotPlain, wantPlain) {
		t.Fatalf("plaintext = %q, want %q", gotPlain, wantPlain)
	}

	// Official Type 7 AES-256-CBC-HMAC COSE_Encrypt0 string and wrapped key vectors.
	symKey, err := NewAes256CBCHMACKey(key[:32], key[32:])
	if err != nil {
		t.Fatal(err)
	}
	const encStr = "7.g1g/owE6AAERegN4I2FwcGxpY2F0aW9uL3guYml0d2FyZGVuLnV0ZjgtcGFkZGVkBFCsTs/7Lgh6WRgNHdGZULjpoQVQXYJbsJat2eG+9CcclU7mqVhwKiZITE/+y7LqmpX+A+QS7iZ3Ng/0/+zZnW/TFQ//5t5qnJl6p0GV3t804h4rSfwEGtXvI27//Uaup0KEq+XU8kwx5m4VSq8JarD48spPgxlrmpLncTpFgIh+Z6YDPc300PsAbOj+bHT+dSLFH7cRHA=="
	decStr, err := symKey.DecryptString(encStr)
	if err != nil {
		t.Fatalf("DecryptString(type 7 AES-CBC-HMAC): %v", err)
	}
	if decStr != "Type 7 AES-256-CBC-HMAC test vector" {
		t.Fatalf("decStr = %q", decStr)
	}

	const wrappedKeyVec = "7.g1g+owE6AAERegN4ImFwcGxpY2F0aW9uL3guYml0d2FyZGVuLmxlZ2FjeS1rZXkEUKxOz/suCHpZGA0d0ZlQuOmhBVA/xHqu2ZfcJysRNmVH5qYlWHBIVgSz8gOKwZsPx3fPmRMza6dheBgQND7/vHtmRYVCp8UGYoT8WT2bgSl2vJy5QY782m9IzoXCLdLl21G0lGTRuwJtAOGfNwx1C8HR1ph44rgUug7rAP2qCc6Dfji2IXL6Y4qxblTC3LoelNcQsDgI"
	unwrapped, err := symKey.UnwrapSymmetricKey(wrappedKeyVec)
	if err != nil {
		t.Fatalf("UnwrapSymmetricKey(type 7 AES-CBC-HMAC): %v", err)
	}
	wantWrappedRaw := make([]byte, 64)
	for i := range wantWrappedRaw {
		wantWrappedRaw[i] = byte(i + 64)
	}
	wantWrapped, _ := NewAes256CBCHMACKey(wantWrappedRaw[:32], wantWrappedRaw[32:])
	if !unwrapped.Equal(wantWrapped) {
		t.Fatalf("unwrapped key mismatch")
	}
}

// TestRFC9679ThumbprintVector verifies canonical CBOR RFC 9679 thumbprint.
func TestRFC9679ThumbprintVector(t *testing.T) {
	x := mustHex(t, "65eda5a12577c2bae829437fe338701a10aaa375e1bb5b5de108de439c08551d")
	y := mustHex(t, "1e52ed75701163f7f9e40ddf9f341b3dc9ba860af7e0ca7ca7e9eecd0084d19c")
	got := coseThumbprintFromMap(map[int64]any{
		-3: y,
		1:  2,
		-2: x,
		-1: 1,
	})
	if hex.EncodeToString(got[:]) != "496bd8afadf307e5b08c64b0421bf9dc01528a344a43bda88fadd1669da253ec" {
		t.Fatalf("thumbprint = %x", got)
	}
}

// TestMLDSA44AndCOSEVectors verifies Bitwarden SDK's official ML-DSA-44
// SigningKey, VerifyingKey, thumbprint, COSE_Sign1 SignedObject, and
// SignedSecurityState test vectors.
func TestMLDSA44AndCOSEVectors(t *testing.T) {
	const (
		skHex        = "a601070250e11a339366953128787c1b2c16b6945803382f048101205905205cc3620a551a0213972ad845e4930f4ecdfe1d10a81ffde8cdd1a0fffc38eefa3fd659028cad345c823074e870ffb9ed12e1d08a407db8f2431f2b75d3934e8a2662c033c8337aec1afdc1bb1babf185d709365a3057b41774dcf08e3877d4fdca2111b778ed53f6cf5b2d46d4a2427ee72c1c08a87e4e231794d8418513bae5e57d65428c41fa0b1031d6bc3b07a15f3349c4361a627c736d4e86fe3285e74277117f57df4bc53a98afcd55a77aee7e1b1465abb72e68ab2da897ceecfb8f7d4f0ced0dcf39506b31a46b795c8cee3ee6d789a1f8f7c35eb20eb17c6af5402954ec6eb41576eb2d65078b9755aca0e3af11f438df2a8abfb35d75b3fd151099735908f9b15a42f5211d4ea691014142adae9c9fdf0cf704bc4197d10f8f5f60be29abc805c6fa0f6192e4d12c8f7d50289e0ea796217f453730ca5af1ac3eb3c8ccc4bc161925806506160489a175a07bcf0f9323a4d05013117ba5f3c6d5bc6f6feadcfd093e40efbc19b8648cc8251d6d2faca5da7b506ec4b9e66b821c4176205b9ce0cd4c358b5e2a742c93b9ddb481feca10bb213925e1c661149c04e84a7809e440c190977cf015f12b6259581c368c70eec633985b78c1108f7ff42d1cb03d9ce957f705b871b57c3705ada6d6b386e647a3bacf846da4feb5c508bc4960c2d1f5378700b118fd2ea20db2790aafb7d39043bd2ab6f8902111a45fb181be8e83fa5a4c43e5d2d56797042f8d0c3e832857db0fccc61e7ea3616b70da0439eedf1a1a40196435c99b24e2ab07f8515272972faeafb2670ff66b237b00bf092da2de98a99ed4319498b4d8385aa68e36974b9c31d44b2dfebda78b3465b859296c63958cbcb587dd82e04c51986fdb9e0f3a2941ef1eac8d3b08c2fcd32ceb9dc434096c7f03e529c82132cd7e242a5668520baf00332a2de8a4f52420378350993bd35c573ba4f32e5ad89ddca1b7b3ddb0a21b0faa3674de2bdcb3519b86ed33a8939e6c7cbb9b9493279db28739b163916776bdcc40f7368000b5cefb3425b77dce84a957642319cb95226e30e119a4e455795b24e627b69881dc87084c3c1972fd170c87bcf4cc228beb4083a063e7a44c4fa8490f48457d12e4cf44b84ef41556e53599c5b4a030b4d07ee6594b6830ac0cb7823f908130fd6d2f3f9b5d65012f8e9abeeb74f4042a2a8c05fcb28f968f15f4230dfce034595141c770c200c1fd710e86d9b4d820ee0f015762526cb5a148e18874a385acef6f9efb77d43bc14936e8aa966dd53a1d2403a820f735fd60f5867570fa93ffae3214dc9ac93b2c191115a0045f71923249a10fdd8aa6ca35f6420fa1c80a867d7f54ef54b465f151de0b9a040c31d7373c81565d503cc1332dc6808533171ff2513a7139dad63b1848ba46f09255e81f7edab6208e62d17955aa43e27c74b5ed77b8d3c66ea50c478760e0db5c1b8970a22e74a29bd07bed0ba7e9c7a1866531889fa516ffd66c363d9558b2716d67809d85f16b4e18f456d5ec2343d08ea601da77676246c26432bfcd935c0d80a1e32fc41b380dff041a2629683540d5f2b9d9ef6101114242508c68987a44a0169bf8fbdabf1954bd54d745f1d66b7367848e43e0c94a6d88ccbdfd65333301d34d06d400e643e36c681c7f475b0026967d68e58af2fbf4800ca7aad6a43a3782b1d9452226ef881d50fcbb7b4df0c8c3b15ca80321cbb928fa8dce4048f01fc48121eaa1da0a954a6150c3d2e42add1b4f58910c2db0869a5481d469ef4bdccec3e7c0a21253fd19ce941b16808bf14fca6fec2b1ba7f771580235034e5ca95763721d6add9aa3914f476b37097ce67b000d5d215820d6b3615887fa819d9b215654a2494c714a64d4b0c9997149ee853c2bc0a415f3"
		vkHex        = "a501070250e11a339366953128787c1b2c16b6945803382f048102205905205cc3620a551a0213972ad845e4930f4ecdfe1d10a81ffde8cdd1a0fffc38eefa3fd659028cad345c823074e870ffb9ed12e1d08a407db8f2431f2b75d3934e8a2662c033c8337aec1afdc1bb1babf185d709365a3057b41774dcf08e3877d4fdca2111b778ed53f6cf5b2d46d4a2427ee72c1c08a87e4e231794d8418513bae5e57d65428c41fa0b1031d6bc3b07a15f3349c4361a627c736d4e86fe3285e74277117f57df4bc53a98afcd55a77aee7e1b1465abb72e68ab2da897ceecfb8f7d4f0ced0dcf39506b31a46b795c8cee3ee6d789a1f8f7c35eb20eb17c6af5402954ec6eb41576eb2d65078b9755aca0e3af11f438df2a8abfb35d75b3fd151099735908f9b15a42f5211d4ea691014142adae9c9fdf0cf704bc4197d10f8f5f60be29abc805c6fa0f6192e4d12c8f7d50289e0ea796217f453730ca5af1ac3eb3c8ccc4bc161925806506160489a175a07bcf0f9323a4d05013117ba5f3c6d5bc6f6feadcfd093e40efbc19b8648cc8251d6d2faca5da7b506ec4b9e66b821c4176205b9ce0cd4c358b5e2a742c93b9ddb481feca10bb213925e1c661149c04e84a7809e440c190977cf015f12b6259581c368c70eec633985b78c1108f7ff42d1cb03d9ce957f705b871b57c3705ada6d6b386e647a3bacf846da4feb5c508bc4960c2d1f5378700b118fd2ea20db2790aafb7d39043bd2ab6f8902111a45fb181be8e83fa5a4c43e5d2d56797042f8d0c3e832857db0fccc61e7ea3616b70da0439eedf1a1a40196435c99b24e2ab07f8515272972faeafb2670ff66b237b00bf092da2de98a99ed4319498b4d8385aa68e36974b9c31d44b2dfebda78b3465b859296c63958cbcb587dd82e04c51986fdb9e0f3a2941ef1eac8d3b08c2fcd32ceb9dc434096c7f03e529c82132cd7e242a5668520baf00332a2de8a4f52420378350993bd35c573ba4f32e5ad89ddca1b7b3ddb0a21b0faa3674de2bdcb3519b86ed33a8939e6c7cbb9b9493279db28739b163916776bdcc40f7368000b5cefb3425b77dce84a957642319cb95226e30e119a4e455795b24e627b69881dc87084c3c1972fd170c87bcf4cc228beb4083a063e7a44c4fa8490f48457d12e4cf44b84ef41556e53599c5b4a030b4d07ee6594b6830ac0cb7823f908130fd6d2f3f9b5d65012f8e9abeeb74f4042a2a8c05fcb28f968f15f4230dfce034595141c770c200c1fd710e86d9b4d820ee0f015762526cb5a148e18874a385acef6f9efb77d43bc14936e8aa966dd53a1d2403a820f735fd60f5867570fa93ffae3214dc9ac93b2c191115a0045f71923249a10fdd8aa6ca35f6420fa1c80a867d7f54ef54b465f151de0b9a040c31d7373c81565d503cc1332dc6808533171ff2513a7139dad63b1848ba46f09255e81f7edab6208e62d17955aa43e27c74b5ed77b8d3c66ea50c478760e0db5c1b8970a22e74a29bd07bed0ba7e9c7a1866531889fa516ffd66c363d9558b2716d67809d85f16b4e18f456d5ec2343d08ea601da77676246c26432bfcd935c0d80a1e32fc41b380dff041a2629683540d5f2b9d9ef6101114242508c68987a44a0169bf8fbdabf1954bd54d745f1d66b7367848e43e0c94a6d88ccbdfd65333301d34d06d400e643e36c681c7f475b0026967d68e58af2fbf4800ca7aad6a43a3782b1d9452226ef881d50fcbb7b4df0c8c3b15ca80321cbb928fa8dce4048f01fc48121eaa1da0a954a6150c3d2e42add1b4f58910c2db0869a5481d469ef4bdccec3e7c0a21253fd19ce941b16808bf14fca6fec2b1ba7f771580235034e5ca95763721d6add9aa3914f476b37097ce67b000d5d"
		rawSigHex    = "a9ac51f0c0f8b81464e2e440ad163fbb500bb8365f6fea3e9e352a611cb13418ddb4d7f8ec628218e9fc1d91313bc47d09cb603aac5c06c5974fa5635b0979c3f13aceeadec1b0c812f5ada327ddaea0048183d6029770af240dbef854072455d985e77d9fef6612961f85d6010404bd17416f9489c155c47bf9b0d91da8a334ba6ded0d91ff6b56643be18f61e996b03bd769f1b3fba78d44551fcdbb045abe02de8a82d8c1d9a7a0069b686f7f2dc8f9a4d07a406ee4225013f30ce11fe6110aba9b000f0711dfad663429dcec2f19b36e158c68053a5f82c4942e07f41a8f69d499fc12317dac9b2e845041455f4501c09879f265df36ce7076b64d89bbec95ae0b8047bfd2113e914f1be12ffd6121109708169d5c35ecead563594f4691fac1331ba30d815599f09e6e9f07e2e821aaea285c47b992414161b1e4b7bfd5a890df6b790fc08597a54b1fb69aeedbb7e96e2d5570b694b55c522a52f5cb48c19058bf9ce0d4038c2188d3a31d287dab50d9cb7e2988c66dc748a58fef6c60b76b26f16082cbcb5ff2b9fa0571ff97784a9b014caec0a052d39255a33166d333926ae5022fcc7652f971d8dd436eb6308f0e66796fe307f999702d5e30d656d8cfaacc6d40a9ea7569c1505c7f69ef7877c32acf72ab3d0ee8e7b521046eda38c3c808f7c22db5d24a65fbe247bb435997e4f6d4979fe323d69bd336e630c8b82d69d8053bc8315b3f04304ffd679dbd781563156e6b04b9c9775e3346dd8948e5cad4354107144b49cff7c53639fbaf1f3d33bbbf54d2443b4a8252fc4eb92d62f09e172c3626ccc0756bcb76259cf527dd1fd5bffa51978b0ff6d7847144e967cda5cc05808b4ed8a6e2773e902d21206e8168dc828ed01975ec571363dd3a48a384b90d8e0166712166d2d1f811113f9d97478d9441fb53dcaf1388b1ad7c7705a6961ba313725982d8685000c9d88ff863f403a3e5e53d463255f299996c79c54bbd19b44d19dd5f03bf237c8e85bf679b9cd7d3bad28ede4f9ac380cb73c2a9dd729ab26ee72b0292643633f915cf1a746eae9987076b08720ec0e480e5933da6e93c75cae1a526fbe77ecf87bd7ca50d44b2ff48738b627d2dd39555bbe86b573bbcb025b5c5a5114fb11170704c0bcf1f602306a3e3db8cf3a6dffa65ff6af40effd93092a6540fb0e9d580d0cc92c17e9345a63dfd385bb2cee276c69e6d2a334e53a62f2bed21eedf0c4e557165a4d6c352c8e8275634686d90a275e5c91f17627d21c51dfb17d348c1126b1860e3d530e0c53e408ef39a2e851a03560cdba4b044324092da3292d16f13c2aa3693ace63e7b5e25f1152e4935d317ff027ae2166aec38bafce06717537ce736552b8e76ecf2ed653b2501213d1daf460a49d01216deddd49ebdb5dcd8a7f4b91df2af295d248cf56c690ba17e4c309ca1b401a2bb7d853d8e37e2d749eb9ee9589180654d00163c68ec4b42db0510369cb51749a2879acc6a0e9c91c85e25885cf121d4fe5a8d3b38c8a4960c3689f086d1174bbc68bcfefadfd8a597391dd9a51373cec245fc5658de294e7ed1be8007930dbf94a5b856f91b72e236054d0eec752da1a6dbde9dce877d93a521dc0fe7d18827fc39552dc31e4fb989dd4785ad26976c15e79f6edf83520574018733af95dfcb56a2dc60fb87db7d24431abb0943720ec847ff292b7214f0ad62fb842a7142e607404b2cc8e1faed707e57d7bba00a17cef83fd9d19dd89695b96a1e1fb5b4862c1aae075ad8e859c8c723d3344c6b9daf2e7153bbb836dc7bb9df05c4d4c0e93f13a8ed6f6cc000ba11e5ee51e845931a2abf2686d13715a986b0570ae746461b406df45876748f3502bf4e0f017496d7cb20b2a37bec99219730e404beb3fbb58ea0d0a83a2672a89eacd297d3fbe545e46746e59533ddaec2b62268ab08bc7c8c50951ab1ba161a54f077c5d7ec76c14dd977fe0dc6290ece1d7fb4468d8ecbbb91af2b3fd46ffa92e08d3d29b51cd55e7bbe0b0654fbaeb0f291eb1d1ec9943e60fd0da622c2db26053f4343cfb704e1b0291b48eb39cc48f1845b6eb35890a18a1906c8684bacea478c7bba39be6d736973200e61317d26732572c237048124405ac8d5562287659f1aa434e166ec8c85daab74e3e748d6d98cf9627687c74fb9cf1e92006e2af25555e6a348f9d431533762a8f4035805e9705573ae4bdd3b1f760161ee926db2bba7a3856b5f214b71a64b58e4c5abf0d44b2e372340e063886efd2c87ffab4d764e76dafca0c8bb3d96c077616a6fa13bb1a0cd22318f3def7dd33a617af71792c84d0b3ae645a46cff53c8b8ae31f58c32c216a861bcf14e277b04fc65832a7d436557f220e8cfc82e2d4ce5e8759c4d4d7c4454a5e587f86da4a1376b594409133632295b89c135e649545cc2fc8093e69efac4ce68fb7e5db72c7a8a89edca687509e1de466931201ffbe2eccb9ca9af56318450929805884b4fe9fc790600e98d0e5c6e67c73056131f7e7c03799e473e3ef14db473fb7c3cc53d3cd9b2dca99a0aacdd415696ab872a608bd074f30d48cd6c2669912185c2ac6b9f05100e7e416fe5b693f9b319ebcca720437e968aae8567da9ff9adf74c8683fffb9cc05d12be98af70a6aa5de6b518add9926329abcab4d1230b015d5df27dd03e5c32bd22dbbcb55baa9a055d4c61d9350433538229db7ac4a6a3c5f06bc8ea9870189fb5f727295c2a21f63c6a19418a200546054554228010759f7c993ef995105e4c7c99c2be3be40e7d3472441817447b7a020674d2d1f7532c7898aa6e8d9800b842890bb06fe1cae8e53969305737aeb61f58d14ff31b97db3993973a40a8234532548d8e6d8f00944b1f8e947919e97192d8379678240b7b2f297a073c3c394b12f258c366b83f5d31e75710e33c576a51d45fbba6a1967415a26006a28603d1dcfad72181b30ee88bc4285e0ae07610bc8aee88f0a2ffc73f357580a42c32ca205488856020b0314fc54b8828cba063fafa611c262aff1904e81814cafd9b5940b0294c66d07b3559d4317519c931185ff43d53a384a4e731a2e0b9a4eb84548009edfd6950857787f48f7e5de3bb0d821b68827b7251f16b428c691ae6268da7272b79f44f315edb02ea74d18baff46d4a63f4ea0c9321877c34edc2eb58c05ee9c571303cbd6094ea868aad9825028da80818835f1f3e13301f0b54156a61f4a7f750392323af22f76d94100698c69fd702c88edd5b956bb2960fd435d075a77341c139fe0194b28e0406a573010a203b5063646f73bbc8d8e3ebf2f60a0d14223036393c4979a0abb9c0ccd8d9dafc080c1f3042596f72a4adafb0c5d6e5e8f01c2126383b656c72808a9093acb3b4c0c9d2d3d4dae8f200000000001023344b"
		wantThumbHex = "fb932d165a6ff31caf0537ecb3c267dcbdac69773de6b739211c00e68969e233"
	)

	sk, err := ParseSigningKeyCOSE(mustHex(t, skHex))
	if err != nil {
		t.Fatalf("ParseSigningKeyCOSE: %v", err)
	}
	vk := sk.VerifyingKey()
	gotVKBytes, err := vk.ToCOSE()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(gotVKBytes, mustHex(t, vkHex)) {
		t.Fatalf("derived VerifyingKey COSE mismatch")
	}
	if err := vk.VerifyRaw(mustHex(t, rawSigHex), []byte("Test message")); err != nil {
		t.Fatalf("VerifyRaw: %v", err)
	}
	tp, err := sk.Thumbprint()
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(tp[:]) != wantThumbHex {
		t.Fatalf("ML-DSA-44 thumbprint = %x, want %s", tp, wantThumbHex)
	}

	// Official SignedObject (COSE_Sign1) test vector with namespace -1.
	const (
		objVKHex     = "a5010702500f1bf29938603187fe8c3c23b2f7108903382f048102205905207efe64c2ee173941c85ec7a7a4bee1cff11f79a3dc12523bd9b56b2d34c274baf61ec619d50af0026d101a835f6ae0b1b7783166e68ced10ddaa03e36f985ada866d240fd66226f13f71a42aeb759f34be3515728518160eec84656f9d5168efc792695644f2eb5f71c048b54087a43386eb86b58739725c16b5fa95ad6d991991c1a5b52f220678e0f0a8b91806f3cb0fddafa18ec3b65227696ddeceda7635af008e69369e019f40e38c9145680b9b10fbd4d3e4769150842916e34f5f700ce5731188e4664ae7c3b19f7eef373177571948d07603979110f71eb42116ca827da63f99a909da359bd43ff981ca981bc1e3a583f5b69481cd50e36d90e43b3590d135c4fa717159f55345f688e246a78ae6836e428fa58d7007d03e973840837f11866ef092c38a995828da941638a5b031d88b4cfd11ae3c0097b4f1795c2fa3a6efee6750888932474960f689bd701a9beefe40f2221bdaff4336f16bd67858218b2b57653fc858129d67a91fa9efe2e0c83517052a83a6e918f893860d124e25309a6c429e59a9aaa58762f279f529e4fa1610d92638186eaa0b85b420f698142c7940a23e4ded8efc4005d8c1999588dc8faa7d1060b2b2710fc33434683b07873fb26704f4b9d65b2c43b33eab8a1ea1c42922a2320fb1a0d052d73368aadec63a957a313eb178079730949746b36557c8c69976c2473ebc10e250112514721c170d1c189fa8940767c080d16f542f2c5fe130896f67ff1e52f2d5e881c6a9b53c3eee55b433efcb63767ff65fda8279b33938f1033579ba945fe9f635413d65f82ac5fb1c6e415144eec4dadddaef8c3679e1082c1bad8e2158ec38618717d7fd61a453f7445d5e5919c8a2bfea1ac74e911d04060b31d8bdfd0714520f1162165f70e576e203a9988ada4f28cd9cda50d0d47141a8e6654cf5c617bedba58666fbded60304d66581429c56d30c822dfb33a2ff72572084beb3f525092fec88f2d77021726341695d71bbd0924354e66b755dbc400af9709fdfb6d04774a79f2944acbae1d32a4b90600d31328345f0c2933b1ebc10a7189f18e05bb1c8f3ef0e9819bf6f0d73c9a1c14232c4a2519d7d113c5319b0d63dfc807dda10e98814a90add0ed5b26d1da39fa7862b88ee07e75249aa5518ce18d18b93fe7e3794e300737f5713e280a2e4b2fe3316ef4ab2d78175ecec4bc04452a054d783d1f1008ab51fd004a1ababe3bb4f2ec4369a2760b87039b6dd802ffdf51289ab274a6fdeeb6253d388a1335a1848d58cfae4744970b67e6129060b4194306b01421f1594b2f42c536037c68bb708d5f6be3f894969c3cdb73296311acc251ac5c134f9a0e8ca326211c0fb99e74737d794cf4febfc373aa2c82f6f43cfc28a535498aceb176a6186e499295ece872b3f6a968369353637ce90762a369baeb781fc5147f1e527c9dd10a681ce142bc8c7cc32eb175005027470945972c624a5dbeac31ae33483478c11194b4004027aa8f3960be1b8d6e8f2b2bd91da6596e873f1c622cad3db744b9cb5b24fb1f84aae5616d138539df8c176c0dad4d633d7f6fbee5f3aca52872895b129b605620e0732d4896c33b8dcc79eba098f22c0cd838b859a85eeaf19a2f42f5c132eb90d47b0033da330217cafdc5c88c527b4d731f02588d97cff14f3e8ba577bb788b9586b4d156e78efcead3c8d74dd7cedd3b2bbf11ad85d44ea34daf639bbb71158606492f7eff28d25eaa5f6e27e7ca4cfdb0c1a30daca8cb1b353efcc8219e3aade8833846bb423209784cba0c4f3c40bf688e6742058f687ae22bda7fd3461657942f167c9d297f65f7a0cb2b6cfd7a622"
		signedObjHex = "84581fa401382f03183c04500f1bf29938603187fe8c3c23b2f710893a0001387f20a055a1666669656c64316c54657374206d65737361676559097471d84ec819b9bfd0a2931d631645c18d7539e2a5ebb5501bbb3b5b1adb29a5b625fc52d3513b63060793cd02b140159a04cf0d518af2b67eb7f4a6e2dbcb4fc0cd7538dbc8240126da8163631e2cc502741577fc300ff55f9c6d09af10b0f97e2d0c05fb5f5c31357daf0ebf05d1ac4bf9e29e55c61165fb4ef9ae6109f357436707a0c9cc8f0c29c7be69ab316e3ae9516bcc3e75fdeee7aca978febf115cb3003608b93155a9ced11629490c1c939c84714268a3edac81c9e858566e973404d5c97bca6faa6d2c7c14b76c445ca500e9a41320264e3f88bdd041f7b6de4dcb8245efa37a463997f7ee8ae690327388c50a0e3e8953a616564c292362c42a459b13b69a7772b2fda671072eb122a80c1cbb9543ca07b5e7ac113aa08087fe3b71dbcf9dc3e9fade6756c0bcfceb91ab576bccf823be02648d224827d9631ea35033205171a392fe5e81fbb375e982fe3cfbe880ba8d996887ff0e073da2836997d1b1a9ef9da7e81151164d7114f19280463317c7d78dc19df6144bc4d3c1841aa7e4702c998020c53efe94689cf0144e17e8059621f20cac144b3a1ce9ae88b2f633e796734c26666c0e670ddb8a5a81e4557cfacccfec3d6f3e6e8c660053f6d2e0da1b24a95d8d692d38896c68dd3326d533578f15a12b600774be0f42516748825425e11dba33b090ae4f9b4cb4ccb2da4ea2e3f32ade02dc78af8eb187a914fba64c2b398a678052e8370a558ad83e9e769e5a44aa07f995721b3963c60f8c8256cb7b06ef32e111ac8d33480feaee24a562618352dbfdaceaa64f153d50a330d306860a110c28cf0979fa5d97851daf2ceacd0b32f0a953d74588ebbdf0f9205f2bd931654fbb7fab5ab4d4fb1b305414003dc601f923a731b23e1f2af7511d92ae970cfb7ffff343c08257eb356ae8cb84a6e628c4f0c43ccd7757066db80708465f3ca31aedfa4c140eaf197fe1d26a96fc52742e40aa9a47021bd9eee5697e5e58eb73d76f636b503c27d2a1f75f406e4312e8e432469bbb442b69c9ff466e558d09dc23a65bc05fd197fae1371c8e4723d24bddfa0f94c1596581714ad8ef39d2e579d014217e098e926bc69c6db47b3ec096eb2cc16832e7e35911328e73ee55a011fe2274c497ff14920e0da7d58e65b06a1be5252ebfb14539b2bffac0fbcee0f498bbeb7c7142e100fc47dfe46a7886e9bfadb9b6ac622669fa87b0b06291291a2b28bf1af9a7add004435d643da2de1906801adf1e8b91230ae8efe1f0da86310d99c4b53aaab6fb64223daa9a6906f8f17c051720856b568d852d06e36694636537113a238ca86422dae98d9b216e4c170f0cf6af3503365995818c8fa0c2ed454fcae3b25bccb71d50653dac435a84c6de26e6741d1d1671d3a58639a1fd59e76ad3836bdcc7f0ac46ea48760c27d944c28738587e06ddb64a078cb68813c2a3aac4d4c6ec850a47f1670bd54e45101af8ae70f6d4932ff86dba8196919fe18180da3b8909af0a758c9623be18c2ea36c45df077aa81443a346c6a18f5e53a96858e43253aeb943569d3cc24184022fd2af0e679ac4935404b9d666b4bfc11bdf928bbded0e440a7dbb5b0e59c3e8e64fba24cd33498b55eb93e3e1261fd26f930dac0d981c7089915df07af3c4cf02d58513a8a6f0a12e1bf04d47ee301bfe49b07a116d663010b9f6dad4f9f3f77d0c15ce1d5c46df04cec8b84cb88381adfac91b280f87d83358cf36a24be9ec0ffe939bc62af3d3a7a5cdde3388de9c7f7557f2829f04e394184adea4c52f0b6b4fb6893f1772f1c124e7a742b38d1d1f90b5036c1c47950ed65081cea722b1c454e96847038cbbd3fd1fbf8427d43988da5172ab9aaf183c8f145961ed81ea3c3bfc2f6a85859b7e954fc3040e6f675e4642029889fcd2443798e03d139058b13817645749a7cd12054fd6091566424fcf73831faaa33437355d313c18c705749cf827575c61f6012310e59a14ddfc538458c23c1859fb858b893a547d15f862e7e917d6e56f4e5f755565a9931907c137a89f7750771b285f375a806859bd98cade828d280f577e1a754fd5d16603a8ed0332269053b432c57cbfddae6311f975bb317db8437655a0a5dd5eeb5d6421de89dac69ad4fd833bd87f508a252e98f522337e74cb34fa36a58f3ae0e2e527835e52d307f6481a20966afc580f9bca73f77bdebdb8e589411aa53080e35737c6ed48a02f91baa278d28d0a351ed369ce0833fa5937e492544349ebdb1944c1b8e1eaa80f5da572d73ec0ed3bd83efd450656e9e53b018b547f642346b57d928d2b7ffe554013602a7dd530634b671fa8f4f7aa8843b893d441c0cdb3cd2c4dfea01038c649efce83daf3749d398d81cff0258eadee607bbabb6102bf9eebc3e0bd04acb0c8b8d5f530b3f5b7cd70a3cdee01e6a2d27d8ab5fd9f05608682fe9edb97a1fb861a9e08054aee8c15a8bbd5eb332de4835ba5241117736960cb9802682efab81fd94a150173cc1ecd05b979ff096423e59c96df1d8382bf7a486ed9662187651b07407af0fec25da87bfbd71b371b18fffcf8df528841fb97d6f09faf7d10900caa2743f74b665694d6dd40bf603583a43f883ebdfd065776660be37250d0d74b8094532b4037c9e604afa7d54f347e2d22b94740c4edfdb0d51d2dbcd79627137041d1d68177071a5e3d900c66514e0b234562ec5b24bd078ef7760cbf4c0e3c4c9162db5de305961b53a27c535546d3e9d150e198d6d66afcbdbc9ea775646290d12ec4b2369fe2582715a9e432e588ffc4caae2304444f965d40dcfa222981968a1b0cce1c9d74674b970d24d9ba434017d4e3c58a499bbdf4d0fe8c064dad01ca456f66daf576ffb5906a904ebddb3124e79bb25400384ad1cff8f61c5ac8004acbd36e081976cf71691d1854f713e186013d060ef6c692c6b98cf9dcb1ee66302180795aec9c90c1bb2be36fa9ad226a017c3775b7f000f49e9bf260293e65365932d170d4aca40cc7b0d8d6ff06e3fb2da36749adb4f4e39e8a9d7ce22e5faa4493d98cca85553949b317f97ed1d7a0e32cdf1c558fcc00c0783f24f4619a884ab12e95fcdaab2d618bbe36a83a9abcb9f9b81fc1e6f0aa2a261f883229a727500e681bfbf3c89c2035a5d72d1a9b6124465023d20245aaa8abeb312e9e46b4f8bf123c80575a22fe4b80245b2f505217d66d550db9396efd9856bada27e20001f55c337c4398e4384518d74d890e87c53f45ba055608ff16a1b9a243c96c04fab0874d6de2f619c6127599ffecc8805134a4f8c959aa0a6afb9c0e4e5eb4b5359698f91acbdc5f6040514162d3e516673858e979d9fa0b1d0e4e7ea13215c636f788592969a9da5a9b3c7cdd0d2d3dbf700000000000000000000000000000f192d42"
	)
	objVK, err := ParseVerifyingKeyCOSE(mustHex(t, objVKHex))
	if err != nil {
		t.Fatalf("ParseVerifyingKeyCOSE(obj): %v", err)
	}
	var msg struct {
		Field1 string `cbor:"field1"`
	}
	if err := objVK.VerifyAndUnwrap(mustHex(t, signedObjHex), -1, &msg); err != nil {
		t.Fatalf("VerifyAndUnwrap(SignedObject): %v", err)
	}
	if msg.Field1 != "Test message" {
		t.Fatalf("payload = %+v", msg)
	}
	if err := objVK.VerifyAndUnwrap(mustHex(t, signedObjHex), -2, &msg); err == nil {
		t.Fatal("VerifyAndUnwrap accepted wrong namespace")
	}

	// Official SignedSecurityState test vector.
	const (
		secStateB64 = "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"
		secVKBase64 = "pQEHAlCUtfc9IVVFoav7f1vqonNYAzgvBIECIFkFIBAgbd6vGDN3Axvxi2tPqUSEXbwpR02cf/oomAGu7Kn0OzX43mOWJXJ4anDmoNUBPqBPFY7zlaPeTK67uCQRJUfBB33K89AhEN3vhClrLM2wRQVCb4exTpeHpRrleNS4goeYG6kYMf31O758Ql4ORQ+1E+uD5BA9X1D/ux3QZMnCAzguQ/XrmsAewB583JIVsYa6dqfW4RHT3cb+04OP1Cof53Ja/xRNbBRPAOczMNn7NWubQpZgoeqzGrZZdIU1TTbaN6WPZ9PGrKZswHW95JmyCjl12eNBX1HGkGHpemUHSHYIKkLWbl9/ZEnOf1hcVZy1RHN7Vbvt4kDi9LHpyz1WYEs0S+rJPPtS0Ne9fk+NYKNwY6bWX+upsy/IM8McTY9ayBB8Ybeo0AYsUs73xEwIbtDron2eFuRbg5MKYMqk9FF+Ksr7zq4mE5SFpo6VuY53U650Ygr9dvhJj8o8r9UKXabNTKNs9t3HozkAUm83ESy0gmxIdRON0x3jBjLElaoQbr46+XILJfkk+4zI+88AuvhBWE0ffpohHe2GFpvz6M1bSdhKsxKfllzL6V1FNUWAGAvPtL3IP39r/z2lsWfSbJLXEEKpbbdCoHcpZECGhfH4Yap4W671XWRrAurn2pWxiLmcD7JAajnU3PRKZDyafFDmN7rUQE3753jApusyx1X6yAuQtWgDTYQv8esOrGGiLUsNw0v49BEWKf1sSgg8pSXamDvwxuA50+0hJ4CqPBoTa5oEGuSZhHbFOy08SSv+7z8BF9g28VZ1XeAyaV/8dbIoBYwU5XymONkiykkf2zNWjB4lIZxbCZONVpNaYYjFdir+y/yx0oVnOdh2Z9oEMrFoCZkZwjU8YUrW4AKcf1utwiIy1jO5EV3ZYkt+xsarWxGUS99LBKuOVJ7RYJXVHunKNap/Etno+E2lPhhvaPtRVKtlV5TpuaFQvC/qU6QRjGR1CfRBtey1exgTxoEf0rNOhHUdGtuwsPv202rFuSyp4AyJNvJ7jqrklYQM1N4AVz8tkQkwPj48xw0PRaLz6L0+iqYFa/5SLAXbwdW5xWOlpLSr/Q7BbuplvXpeY0rNNerBM7yI7L2pImJ4P/69NDtI9tw7FTkHp9sWcWc+pIm1uqha/J9/i7anCrrgUz96X4BpVV9N+9AkkT+DJo7DzhxDm40xEVXTaT3i8NYrwMdIpVhS81t9buXy4BJMvg82k6wCKTWLGOtu3kZL19aFmYx1CD594aUG1+TblXN2oMYqhJh4e1YfUmw0WCUZO53ynftsY3YUPerc6PDVg4MEKAi3pa2FbGQ1ejBNiytxQBzADGTQpYRL0UAF06SywSjNeHGEmNbIe5eQ1/OwRma6ysNqm7/Yrbf98Ro4MTjqaXoUvn66I9DVvZKu25gVFkqqiv7RcWBTyjWOziq7c+ifOFSgUT+2dIGkUhlj4U62ItgliAxVcOUNpkecBtPIetniDj3ONN+/1TFh/7s594sZTC9O5kInLB8pnqGSdj1LsjiISfHTUOKRtbWGOChU3KW98lZLdVktILGQMpcY2biDLc29jbvmC/f8uIjHZ6FtBU6uksx1UpvGGemQLURFo19F1PjXua4iGXw9N66l8aWlS7xLm4xlLxIpwfTV5c0LgVAc+rg3GFuSV4Bzqe2QVjhvMwRLOPYMnqIS51kYqxK5nrQ7jQfhblwVUQrCG/KDrnhkiTHX8TKKo9USVsXpl1ezk6la2G54F6tPUExaR1g="
	)
	secVK, err := ParseVerifyingKeyCOSE(mustB64(t, secVKBase64))
	if err != nil {
		t.Fatalf("ParseVerifyingKeyCOSE(sec): %v", err)
	}
	ver, err := VerifySignedSecurityState(secStateB64, secVK)
	if err != nil {
		t.Fatalf("VerifySignedSecurityState: %v", err)
	}
	if ver != 2 {
		t.Fatalf("security version = %d, want 2", ver)
	}
}

// TestDataEnvelopeVectors verifies both the legacy XChaCha20-Poly1305 and
// current AES-256-GCM frozen DataEnvelope test vectors from bitwarden-crypto.
func TestDataEnvelopeVectors(t *testing.T) {
	type testData struct {
		Version string `cbor:"version"`
		Content struct {
			Field uint32 `cbor:"field"`
		} `cbor:"content"`
	}
	cases := []struct {
		name    string
		cekB64  string
		envB64  string
		wantAlg SymmetricAlg
	}{
		{
			name:    "legacy_xchacha20",
			cekB64:  "pQEEAlB5RTKA0xXdA7C4iQE4QfVUAzoAARFvBIEEIFggQYqnsrAfeFFTaXGXB54YrksB6eQcctMpnaZ8rG6rMJ0B",
			envB64:  "g1hLpQE6AAERbwN4I2FwcGxpY2F0aW9uL3guYml0d2FyZGVuLmNib3ItcGFkZGVkBFB5RTKA0xXdA7C4iQE4QfVUOgABOIECOgABOIAgoQVYGLfQrYHVWxRxO6A8m/yp5DPbBIn3h8nijlhQj4jFwDLWfFz7le1Oy8dTls5vdEFg/FjjsPvXicI2bdb5KDdJCz/YkEu0kqjpQwdCcALpJLVJwgQQeKIeU2klBHEPZjnlLpRRXeCUp5c5BYQ=",
			wantAlg: SymAlgXChaCha20Poly1305,
		},
		{
			name:    "aes256_gcm",
			cekB64:  "pQEEAlDLIx+izSLk9h9sVjHFzpKoAwMEgQQgWCDWM3iwTX2/LHTIaXS0cPIKCYFZethtKyD6Pucdt4fkGQQEBAQ=",
			envB64:  "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUMsjH6LNIuT2H2xWMcXOkqg6AAE4gQI6AAE4gCChBUyoF/oGEm+lJYrjjgdYUGIH5LnQjqFMWo2BJORVPYH2+hEWkxIn3tRgAMHNwIr0nTXMVD1EyVGZOsHSDMPqn2HaYrDeR5s+Rg0ezZ2WLh8n2FbdC44A/ExOms4IHcyT",
			wantAlg: SymAlgAes256GCM,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cek, err := ParseSymmetricKey(mustB64(t, tc.cekB64))
			if err != nil {
				t.Fatalf("ParseSymmetricKey: %v", err)
			}
			if cek.Alg != tc.wantAlg {
				t.Fatalf("cek.Alg = %v, want %v", cek.Alg, tc.wantAlg)
			}
			var out testData
			if err := UnsealDataEnvelope(tc.envB64, cek, -1, &out); err != nil {
				t.Fatalf("UnsealDataEnvelope: %v", err)
			}
			if out.Version != "1" || out.Content.Field != 123 {
				t.Fatalf("unsealed = %+v, want version=1 field=123", out)
			}
			if err := UnsealDataEnvelope(tc.envB64, cek, -2, &out); err == nil {
				t.Fatal("UnsealDataEnvelope accepted wrong namespace")
			}
		})
	}
}

// TestSealedCipherBlobAndAll8CipherBlobV1Vectors verifies the official
// SealedCipherBlob vector and all 8 CipherBlobV1 type vectors from bitwarden-vault.
func TestSealedCipherBlobAndAll8CipherBlobV1Vectors(t *testing.T) {
	const (
		wrapKeyB64 = "ytx2yTeNHMbFXIV0Et+PdH12TP6Od/SSJPryvQPqh3xacJI6Z1f3fyRjvNa5mhq/jncIN6KRkv+2j3EaS2D9cA=="
		sealedBlob = `{"format_version":1,"wrapped_cek":"2.lWM2PaWJINJGmKz4FMN8ew==|bZ5qtkbxjniS1098TVzm63IKQOUgffznGkPP9LqvT5i7Y9wLjlhpxAB2h3icZvgGGtlMBWv5I21GnlcNjG830EBFyC+VaaeJtJoslu0+zpo=|jy4zv45oVDgbBV9N+E38I1KKHgMbZ+agJvGgHH+82Ls=","envelope":"g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUOsIztihvsPzeLfnHjp76pY6AAE4gQI6AAE4gAGhBUzhTmCubZnEmR36ZJtYcUPFbv7gfSbFKNpQVoO/LB0Rc+xusns6bnK5oX972HnKQ6JRX4lYGrHoXxQFU15WJFqEVFR9QJf3wb3UjdVQ9d0aIGZuPr3H+TGr8rNk0UrEDcPsPrLEoEMkPgXqCwpd9aevAJM/6UqnzsqEK4NSBBTT"}`
	)
	wrapKey, err := ParseSymmetricKey(mustB64(t, wrapKeyB64))
	if err != nil {
		t.Fatalf("ParseSymmetricKey: %v", err)
	}
	v1, err := UnsealSealedCipherBlob(sealedBlob, wrapKey)
	if err != nil {
		t.Fatalf("UnsealSealedCipherBlob: %v", err)
	}
	if v1.Name != "Test Cipher" || v1.Notes == nil || *v1.Notes != "Some notes" {
		t.Fatalf("unsealed header = %+v", v1)
	}
	kind, td, err := DecodeBlobTypeData(v1.TypeData)
	if err != nil {
		t.Fatalf("DecodeBlobTypeData: %v", err)
	}
	if kind != "secureNote" {
		t.Fatalf("type = %q, want secureNote", kind)
	}
	if sn, ok := td.(*BlobSecureNoteDataV1); !ok || sn.SecureNoteType != 0 {
		t.Fatalf("secureNote = %#v", td)
	}

	// All 8 official CipherBlobV1 vectors.
	type vec struct {
		name     string
		cekB64   string
		envB64   string
		wantName string
		wantType string
		check    func(t *testing.T, b *CipherBlobV1, td any)
	}
	vectors := []vec{
		{
			name:     "secureNote",
			cekB64:   "pQEEAlCaokgVSxN9/91ldE8dxO6XAwMEgQQgWCDewhgXk6Aa3zs1Z/sEWOamUZNd6gUAnw1LLv5Y9zfewAQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUJqiSBVLE33/3WV0Tx3E7pc6AAE4gQI6AAE4gAGhBUz7JektkAWXSeN3039YdmbFif4KFhV4rp2Y+bo965vKZ5hf7DP7BYUGJsygeRN0e30k0JYiYcrQoLusbdqV/mM4KYvxvmsaHUoxTOkjcIvIWHZDsrZTiykwPKDuwhM/0YOv1j5hodQAN1l3s47clSMoRZj7o1y9133O3ew3R4gJPUivgZU=",
			wantName: "Test Secure Note",
			wantType: "secureNote",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				if sn := td.(*BlobSecureNoteDataV1); sn.SecureNoteType != 0 {
					t.Fatalf("secureNoteType = %d", sn.SecureNoteType)
				}
			},
		},
		{
			name:     "login",
			cekB64:   "pQEEAlAPiJuk0g1gP+wJaLiQu5I8AwMEgQQgWCAj4jncSOTYNONjGNiV6dS5cI0dHd2CT+WZd+U4Ico24wQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUA+Im6TSDWA/7AlouJC7kjw6AAE4gQI6AAE4gAGhBUz9wJ+LiuSbPq/KWCdZAvXL/naP/T1Nwq6W5PifCb3wLwRX9GG3+q1E6LyKy4CXFUPTqo6H8zprGTa37Zi+Jim3/B2VUSwU2TWx/tks4w5uSD8kMlGFst3FDp6Z5kIYJqhdU/QTZ+7a7AqSPknMjCqvyQ5uOP+MfXm2K8atZrrudZExbprYD028P0zaJlSZYyshziyZvZ0PRNu3JI/4gAd+HmCL9/xCiraq+d43CSo8JLhcD5OY+2BB3wrjwLGGcmPrSMfMN4/OvYWZhm03bJUli3tLhJ9Q8GWydCyukg2pw7DuQu0BAAM6tMAOOfuRXw/X2cKoH9TWBlstsb8l9ILKJBqWQzn9dIWlphyCq/7bBsUyk9W828e6B7uYJIpkdTXRqmmyWdvgtZXFoDDYnoVBskngsefHtkI4G0CFSnNPO6T69aJHSSDAxwHGZpkoXXA8AYl5WmDcLmj9luODqEnc9GcqPvwHIPG5g8pkWZvO171yJKtj4tiSgjwOYa5b52XePsP6HZvu92Tx2Ttz50ic+NXvvLIhzRb9dGdUaiJtqK+apBl4DYyyU/2BMcDN5YTqCh3C3/dy8LXua52uMy6A8OkGpB/3vWtdIUYgkj7+AJ6iVTTW5fcveG7xk56icr0iBMf66W1EnHXov2/ElzumXoTWJSOl0+kr0FnxLv3JlhJ3cm3k5qQSIpYX19cUyMh+yGAvQ7bmemailRXEeXUbFSFQF78oWciqVOrLtIREaOMK27lM+jcWm9btjsIRxLuyFD5EJBoTgOlA+kZMn4pFWz2AEywVloyeXTBzNSnuUF7CiXorG5V3XGm9sPubbibQkqjMt4y0oFtngqHXKnKfvSUZ5+o6lhYOGYNK2TiBIJgAXMB8Sfo1J/45zWtKSKWsa2mdKGQ9tm8Kr+O/8I0zegdrWyUS7kYwDzKJj1TGxRQLVLwgzNYCK+oXvmpkC2KIQ/lPg+/zMVW7w9WpycDiC5EacgEedlXdSA5dtiA2RlHnBrK764JJ1PPAGFtUn3lwbsae",
			wantName: "Test Login",
			wantType: "login",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				l := td.(*BlobLoginDataV1)
				if *l.Username != "testuser@example.com" || *l.Password != "p@ssw0rd123" || len(l.URIs) != 1 || len(l.Fido2Credentials) != 1 || l.Fido2Credentials[0].Counter != 42 {
					t.Fatalf("login = %+v", l)
				}
				if len(b.Fields) != 1 || b.Fields[0].Type != 3 || b.Fields[0].LinkedID == nil || *b.Fields[0].LinkedID != 100 {
					t.Fatalf("fields = %+v", b.Fields)
				}
				if len(b.PasswordHistory) != 1 || b.PasswordHistory[0].Password != "old-password-1" {
					t.Fatalf("passwordHistory = %+v", b.PasswordHistory)
				}
			},
		},
		{
			name:     "card",
			cekB64:   "pQEEAlCOneAvUpRs1bkY1G9d0HxpAwMEgQQgWCD9DYLYWqJdpI8czBpGAOv6kXC9q1se0Er1YsR/1QGADgQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUI6d4C9SlGzVuRjUb13QfGk6AAE4gQI6AAE4gAGhBUwA8OpzwwkmV3h49A5YtnbGJfwOcro4wPy7oz94jSe3lOzZ8HWApuTBdb+bbMWgE41aFA4dIOpK75sJ6tyOfSjne2hXbaFodCiV0NQTFaySxTmlvGy5jkM1V4QNRb3oqZpjHS3OQKofYPMPF9Ej/5ZiDLtMbg3dr2fDGv6lp88/eWbVk99axYsu5ha2tBnAF7/oOMH7kL13ZeQKTQDhDs3eD/4WQmO0QkhSjqzYY+/YOQYqhlU5kXkgEC5fyEXC2T99lcTZ",
			wantName: "Test Card",
			wantType: "card",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				c := td.(*BlobCardDataV1)
				if *c.CardholderName != "John Doe" || *c.Brand != "Visa" || *c.Number != "4111111111111111" {
					t.Fatalf("card = %+v", c)
				}
			},
		},
		{
			name:     "identity",
			cekB64:   "pQEEAlAMZd6ap8zi/tpJkrHNH8XYAwMEgQQgWCBkTwn0OLhmIkJo1OOX5oASqjxdJHJyKkgVvq04Kmm4/QQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUAxl3pqnzOL+2kmSsc0fxdg6AAE4gQI6AAE4gAGhBUx20m3PMk2HXJqRp8RZAZcwDPowg8xsr9fSA6TTgc/GQeOtPQDxRAoBPySS2ynlUIiXSn61JiwwVmPhx14jxXcSEm9CFkv2iAvc67ucwBWfv8hCG0j+piB1rYEuJe10V8Vb4U3x55HKSN/xI+Psqx5WL9iJNOLmTe+WxrHQLKMoapAdoEZ8lTGAX6x9zIY3niJ7Ct77yL5JycFkpdrXPcCxsBdw6zxxQwsx4RKz33CmCl9GKOMm8MiefWWOfyy1PD0U2M2+rnCDxcQ5Dk4rR8A+xQbHC5fAVkLtuYxYE0fdHwW+WQh6rMtOTAFz/0Gi66mb3RHhXgsj8UkA/reu+frAAPDsV+zNkcQg2Ff07iQPYRMbZH/mAaIUE00IwhhacaiRlyrRzcR/lXdx0rABOBdR36XgowFQql9cHRgRJC7FpGgRr0vyh81DHLC4q3mtHMykGCkeSi1Gn7c5kAKiss8gAdPlULVQf2l8GpDwtZK4y813h87DQasND/3XlDMLiZlf39B3f22VdEU9VGYKYXguDQxThPUvCBQ2NWC9FnVvjGZ39aR6Gw==",
			wantName: "Test Identity",
			wantType: "identity",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				id := td.(*BlobIdentityDataV1)
				if *id.FirstName != "John" || *id.LastName != "Doe" || *id.Company != "Acme Corp" {
					t.Fatalf("identity = %+v", id)
				}
			},
		},
		{
			name:     "sshKey",
			cekB64:   "pQEEAlBqlZpO8adnuQ/yGgGMfkzFAwMEgQQgWCD55+AbYHk2ymJGpP0aMwzUVGg2Yt6ZJuPA5o4aLWexrAQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUGqVmk7xp2e5D/IaAYx+TMU6AAE4gQI6AAE4gAGhBUwJ4TzekCspCMVPjshZAUtpSZuvn2qgDLC1A0ZWiO4cxKJ/I1Xo1dMeqXpMPwBtXmV/wiOe9korAocRWsDM52BwEHJEXQa1hOi70IlD6y4awMjUgjoNNtRqgr4MHRjcs/muGA7OL6GDiZZJMBM7coRY21jtIDu8Iedcf0ExsrSAWJ0KcNAZCRzs99fAY9F2bBBZfxdKulRL9sfVp+ClgWjXTpPHyX1Rj22G+IiA4a+mL6H8Ofv898HTUH8ia7jyoloT/1ZiQZk5Ma1OLz/viy8HIgbF5G66bJTCDoggDZyW27x8Uz1NKAsxXh0XbwRCGXTZqTyE6O4jP6lEaDj/K9kVxsYXAY4GzlfIiL3Ui3WzPDHxNhJ0vBZne1lL8/XMeDM1PDWrnx8iqSW7W/Nj54QZ5aBeTehoOLziNH7gkNH3VUp1gsGyFwmwTq399GqeP5uFEfv8I3LXP4wW",
			wantName: "Test SSH Key",
			wantType: "sshKey",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				k := td.(*BlobSSHKeyDataV1)
				if k.Fingerprint != "SHA256:abcdefghijklmnopqrstuvwxyz012345678901234567" {
					t.Fatalf("sshKey = %+v", k)
				}
			},
		},
		{
			name:     "bankAccount",
			cekB64:   "pQEEAlBRIdXqvrNOfkzeLHxjudmcAwMEgQQgWCDIEqq6E9Dq35sIu0/PTsgNL2eeXWx8bpYKF0/vwkCrnAQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUFEh1eq+s05+TN4sfGO52Zw6AAE4gQI6AAE4gAGhBUw1W01pp8/7T74igmFZAUPOFKq8Oa0lA6sBTD+HzsbHfCs34ObvbS2wdRKTE/byFr0XUUe52I2K5woob2a88V3uo+Z5RUGoMAoMDa112jTE9G0STkHW/a2NQcf+MymjDYJpXcvk1apUWGHoaP3zMEwpn66TruyhygeNKi+/9NEzAcGw4aFdihsuFkwnv/BcHu1taA3QrmApluvlm0Nz5HFA/AZ+7Xsji1cavU1z5SwFE4oYhr5WNWrd1iq6Jobse+stYIPqvglAlbBxVMviFtF69I8KjUAzlrncirxlPTYpdnjlACcKYNKpUQKDd2HR7/V1/LLN+loyd7Zf5RYnmxjhhYITRPC29mzWKmclKR8gqMA0owUi3JZUV3AAXOEeHuvwLQDyq5LAltWYg5rL7Qnh9UrvUAmIKQw03UTI/GAsW4CZ8QjotHnu/YnKP0n9npUCPw==",
			wantName: "Test Bank Account",
			wantType: "bankAccount",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				ba := td.(*BlobBankAccountDataV1)
				if *ba.BankName != "Test Bank" || *ba.IBAN != "US12345678901234567890" {
					t.Fatalf("bankAccount = %+v", ba)
				}
			},
		},
		{
			name:     "passport",
			cekB64:   "pQEEAlAdd8yJ1rFEAWuksaEb7KB9AwMEgQQgWCC4bMyBmuJbMrswZCSjLRdwkadM2KpUPyuxV4BAWi0RkAQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUB13zInWsUQBa6SxoRvsoH06AAE4gQI6AAE4gAGhBUyuATHGH/+PUzxQ1PBZAX7OOV2WTlm8knramEjS2jv3JtN0XcvlWEODa69gMimmlHN/ar3BRiMsa1aE5Fgp7utumJAWmgoSry5hhuxC6s3XuBcjmnJp1cVDvDT641b/JXGXKrLCMg6Bam9J4g1q+cvhVJwI7I6ysHBWlBp0Ej/iX8ePx1zgiADvswvdy6zDPTODk6qAJ+3mZyWdKs7OzNexPUz7TJtrBgCuPxduCsfLiTHAQARV9KEF9Z/KHflEYN3Kmvp6iFqbNFp5DhC/9auESP03Hsdnmf6lYBJWIA5Hzmntmw3YUvQzvCImT8vXDqpI1KeWK+1L1kuZhIWSq8/iCssAtn2S+WIS0frIKXlkblbHv7BDDfcz88dZH4Ev5sr3kAQuoeV3ec352g4ewhRLOD+1fXaCsQtyPF/SvqOLjZYxWfW0qcBJ5MK2XeuMoVGLYguvZ+S9Xr++vG7hjGMbu/Ztia+56NoaCDNkBE/E+Uv0t8C/3f0biGgDOH+WZZvw3+KiTRNwjcPL28qc",
			wantName: "Test Passport",
			wantType: "passport",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				p := td.(*BlobPassportDataV1)
				if *p.GivenName != "Jane" || *p.PassportNumber != "P12345678" {
					t.Fatalf("passport = %+v", p)
				}
			},
		},
		{
			name:     "driversLicense",
			cekB64:   "pQEEAlAh7X5+MDiYrWLAVtBecSZDAwMEgQQgWCAFjJ1GLG3Vc0lzbpWcZfPTG9/ukLIAet+2fHkMr8MvAAQEBAQ=",
			envB64:   "g1hHpQEDA3gjYXBwbGljYXRpb24veC5iaXR3YXJkZW4uY2Jvci1wYWRkZWQEUCHtfn4wOJitYsBW0F5xJkM6AAE4gQI6AAE4gAGhBUzpEmg3TfBSO0qSElFZAVFcHN2SAyu3qBqVEwtz7oYZEfhB34ZWFkZEbgXSwDqsoAXsEiSRi3BCJhZlLppI9UMFkRFQ1OtGCA4rjFsE6wdxjXDhJYbX+PMuP878Y42mZlvJBUfEPd06Loi5ZUos4XdZ3NKdmBSJTyvsPE4GvA+pes5d0iN6SK5vRd/t42wHEriEvPpcAPsbFPV6p94B+278sGk4KGv6tEz5pnCx1D3wjTmwMCfQXdhqyaQI+K6Sm3W+3PT3HR4OwgBuxrr1snpDOpPcrd+jwowlyvYV+Jug2ajl31gYWPq2IGF9MMikVly7e34d5U6RIGUI3QtVOcjp3B8T4IcifctbSA4kSaqRFxi6q7QKxN5HOFu6wcGe4e+c+VQIbbUWV4i6c5AE4l3zYZJARpWO3sHoVxcecKlVQe62TZ96avZGyWhr+ieIedrglPId8aiky9pUfcUSHqdx",
			wantName: "Test Driver's License",
			wantType: "driversLicense",
			check: func(t *testing.T, b *CipherBlobV1, td any) {
				dl := td.(*BlobDriversLicenseDataV1)
				if *dl.LicenseNumber != "DL-987654" || *dl.LicenseClass != "D" {
					t.Fatalf("driversLicense = %+v", dl)
				}
			},
		},
	}

	for _, tc := range vectors {
		t.Run(tc.name, func(t *testing.T) {
			cek, err := ParseSymmetricKey(mustB64(t, tc.cekB64))
			if err != nil {
				t.Fatalf("ParseSymmetricKey: %v", err)
			}
			b, err := UnsealCipherBlobEnvelope(tc.envB64, cek)
			if err != nil {
				t.Fatalf("UnsealCipherBlobEnvelope: %v", err)
			}
			if b.Name != tc.wantName {
				t.Fatalf("name = %q, want %q", b.Name, tc.wantName)
			}
			kind, td, err := DecodeBlobTypeData(b.TypeData)
			if err != nil {
				t.Fatalf("DecodeBlobTypeData: %v", err)
			}
			if kind != tc.wantType {
				t.Fatalf("type = %q, want %q", kind, tc.wantType)
			}
			tc.check(t, b, td)
		})
	}
}

func TestV2SymmetricKeyRoundTrips(t *testing.T) {
	uk, err := NewXAes256GCMKey()
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := uk.ToEncoded()
	if err != nil {
		t.Fatal(err)
	}
	if len(encoded) <= 64 {
		t.Fatalf("V2 encoded user key len = %d, want > 64", len(encoded))
	}
	parsed, err := ParseSymmetricKey(encoded)
	if err != nil {
		t.Fatalf("ParseSymmetricKey: %v", err)
	}
	if !parsed.Equal(uk) {
		t.Fatal("parsed V2 key does not equal original")
	}

	// Encrypt/decrypt string (Type 7 with 32B block padding).
	enc, err := uk.EncryptString("hello v2")
	if err != nil {
		t.Fatal(err)
	}
	if !IsCOSEEncString(enc) {
		t.Fatalf("expected type 7 encstring, got %q", enc)
	}
	dec, err := uk.DecryptString(enc)
	if err != nil || dec != "hello v2" {
		t.Fatalf("DecryptString = (%q, %v)", dec, err)
	}

	// Wrap/unwrap V1 key and V2 key under V2 key, and V2 key under V1 key.
	v1Raw, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	v1, err := ParseSymmetricKey(v1Raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		wrap   *SymmetricKey
		target *SymmetricKey
	}{
		{"v2_wraps_v1", uk, v1},
		{"v2_wraps_v2", uk, uk},
		{"v1_wraps_v2", v1, uk},
		{"v1_wraps_v1", v1, v1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, err := tc.wrap.WrapSymmetricKey(tc.target)
			if err != nil {
				t.Fatalf("WrapSymmetricKey: %v", err)
			}
			got, err := tc.wrap.UnwrapSymmetricKey(w)
			if err != nil {
				t.Fatalf("UnwrapSymmetricKey: %v", err)
			}
			if !got.Equal(tc.target) {
				t.Fatal("unwrapped key mismatch")
			}
		})
	}

	// Signing key wrap/unwrap + SignedSecurityState + SignedPublicKey round-trip.
	sk, err := NewMLDSA44SigningKey()
	if err != nil {
		t.Fatal(err)
	}
	wrappedSK, err := uk.WrapSigningKey(sk)
	if err != nil {
		t.Fatal(err)
	}
	gotSK, err := uk.UnwrapSigningKey(wrappedSK)
	if err != nil {
		t.Fatal(err)
	}
	signedState, err := gotSK.SignObject(securityStatePayload{Version: 2}, SigningNamespaceSecurityState)
	if err != nil {
		t.Fatal(err)
	}
	ver, err := VerifySignedSecurityState(b64(signedState), gotSK.VerifyingKey())
	if err != nil || ver != 2 {
		t.Fatalf("VerifySignedSecurityState = (%d, %v)", ver, err)
	}
	signedPub, err := gotSK.SignObject(SignedPublicKeyPayload{
		Algorithm:     PublicKeyAlgRSAOAEPSha1,
		ContentFormat: PublicKeyFormatSPKI,
		PublicKey:     []byte{0x30, 0x01, 0x02},
	}, SigningNamespaceSignedPublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pubPayload, err := VerifySignedPublicKey(b64(signedPub), gotSK.VerifyingKey())
	if err != nil || pubPayload.Algorithm != PublicKeyAlgRSAOAEPSha1 || !bytes.Equal(pubPayload.PublicKey, []byte{0x30, 0x01, 0x02}) {
		t.Fatalf("VerifySignedPublicKey = (%+v, %v)", pubPayload, err)
	}
}
