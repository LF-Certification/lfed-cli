{ lib, stdenv, buildGoModule, installShellFiles, makeBinaryWrapper, src, version }:

buildGoModule (finalAttrs: {
  pname = "lfed";
  inherit src version;

  # go.mod replaces sdk with ./sdk; proxyVendor keeps ./sdk out of cached goModules.
  proxyVendor = true;
  vendorHash = lib.fileContents ./vendor-hash;

  subPackages = [ "cmd/lfed" ];
  env.CGO_ENABLED = 0;
  ldflags = [
    "-s"
    "-w"
    "-X go.ed.linuxfoundation.org/lfed/internal/build.Version=${finalAttrs.version}"
  ];

  # Unit tests run with -race in CI across the root and sdk/ modules.
  doCheck = false;

  nativeBuildInputs = [ installShellFiles makeBinaryWrapper ];

  postInstall = ''
    wrapProgram $out/bin/lfed --set LFED_NO_SELF_UPDATE 1
  '' + lib.optionalString (stdenv.buildPlatform.canExecute stdenv.hostPlatform) ''
    installShellCompletion --cmd lfed \
      --bash <($out/bin/lfed completion bash) \
      --zsh <($out/bin/lfed completion zsh) \
      --fish <($out/bin/lfed completion fish)
  '';

  meta = {
    description = "Linux Foundation Education platform CLI";
    homepage = "https://github.com/LF-Certification/lfed-cli";
    license = lib.licenses.asl20;
    platforms = lib.platforms.linux ++ lib.platforms.darwin;
    mainProgram = "lfed";
  };
})
