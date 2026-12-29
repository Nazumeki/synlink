import 'dart:convert';
import 'dart:io';

import 'package:code_assets/code_assets.dart';
import 'package:hooks/hooks.dart';

Future<void> main(List<String> args) => build(args, (input, output) async {
  if (!input.config.buildCodeAssets) return;
  final code = input.config.code;
  final os = code.targetOS;
  final arch = code.targetArchitecture;
  final root = input.packageRoot.resolve('../');
  final library = input.outputDirectory.resolve(os.dylibFileName('synlink_core'));
  final ios = os == OS.iOS;
  final target = ios ? input.outputDirectory.resolve('core.a') : library;
  final env = {
    'CGO_ENABLED': '1',
    'GOOS': os == OS.macOS ? 'darwin' : os.name,
    'GOARCH': arch == Architecture.x64 ? 'amd64' : arch.name,
  };

  // Flutter filters the environment of hooks, including Go's custom cache paths.
  final tools = File.fromUri(input.packageRoot.resolve('.native-tools.json'));
  var zig = 'zig';
  final configured = Platform.isWindows && await tools.exists();
  if (configured) {
    final paths = jsonDecode(await tools.readAsString()) as Map<String, dynamic>;
    env['GOMODCACHE'] = paths['GOMODCACHE'] as String;
    env['GOCACHE'] = paths['GOCACHE'] as String;
    zig = paths['zig'] as String;
    output.dependencies.add(tools.uri);
  }

  Future<String> run(String program, List<String> arguments) async {
    try {
      final result = await Process.run(
        program,
        arguments,
        workingDirectory: root.toFilePath(),
        environment: env,
      );
      if (result.exitCode != 0) {
        throw ProcessException(
          program,
          arguments,
          '${result.stdout}\n${result.stderr}',
          result.exitCode,
        );
      }
      return (result.stdout as String).trim();
    } on ProcessException catch (error) {
      if (os == OS.windows) {
        // MSBuild hides unstructured hook output unless Flutter is run with -v.
        const setup = r'Run pwsh -File .\tool\setup-windows.ps1 in gui and retry.';
        final detail = const LineSplitter()
            .convert(error.message)
            .where((line) => line.isNotEmpty && !line.startsWith('go: downloading '))
            .firstOrNull;
        final hint = configured ? 'Run flutter build windows -v for details.' : setup;
        final reason = program == zig
            ? 'Cannot run Zig to build the Windows DLL. $setup'
            : 'Go build failed. ${detail ?? ''} $hint';
        stderr.writeln('Synlink : error : $reason');
      }
      rethrow;
    }
  }

  final appleFlags = <String>[];
  if (os == OS.windows) {
    // cgo needs a GNU-compatible driver, independent of Flutter's MSVC runner.
    await run(zig, ['version']);
    final cpu = arch == Architecture.arm64 ? 'aarch64' : 'x86_64';
    env['CC'] = '"$zig" cc -target $cpu-windows-gnu';
  } else if (os == OS.linux) {
    env['CC'] = 'clang';
  } else if (os == OS.android) {
    final triple = switch (arch) {
      Architecture.arm => 'armv7a-linux-androideabi',
      Architecture.arm64 => 'aarch64-linux-android',
      Architecture.x64 => 'x86_64-linux-android',
      _ => throw UnsupportedError('Android architecture $arch'),
    };
    final clang = code.cCompiler!.compiler.toFilePath();
    env['CC'] = '"$clang" --target=$triple${code.android.targetNdkApi}';
  } else if (ios || os == OS.macOS) {
    final sdk = ios ? code.iOS.targetSdk.type : 'macosx';
    final sysroot = await run('xcrun', ['--sdk', sdk, '--show-sdk-path']);
    final version = ios ? code.iOS.deploymentVersion : code.macOS.deploymentVersion;
    final cpu = arch == Architecture.x64 ? 'x86_64' : 'arm64';
    final platform = ios ? 'ios' : 'macos';
    final simulator = sdk == 'iphonesimulator' ? '-simulator' : '';
    final triple = '$cpu-apple-$platform${version.major}.${version.minor}$simulator';
    appleFlags.addAll(['-target', triple, '-isysroot', sysroot]);
    env['CC'] = 'clang -target $triple -isysroot "$sysroot"';
    // Flutter rewrites the install name when bundling the library. Leave room
    // for a longer path in the Mach-O load commands.
    if (os == OS.macOS) {
      env['CGO_LDFLAGS'] = '-Wl,-headerpad_max_install_names';
    }
  }
  await run('go', [
    'build',
    '-trimpath',
    '-ldflags=-s -w',
    '-buildmode=${ios ? 'c-archive' : 'c-shared'}',
    '-o',
    target.toFilePath(),
    './gui/native',
  ]);
  if (ios) {
    // Go supports c-archive on iOS. Flutter bundles the resulting dylib as a
    // signed framework, with the same asset ID as the other native platforms.
    await run('clang', [
      ...appleFlags,
      '-dynamiclib',
      '-Wl,-headerpad_max_install_names',
      '-Xlinker',
      '-force_load',
      '-Xlinker',
      target.toFilePath(),
      '-lresolv',
      '-framework',
      'CoreFoundation',
      '-framework',
      'Security',
      '-framework',
      'Foundation',
      '-o',
      library.toFilePath(),
    ]);
  }

  output.assets.code.add(
    CodeAsset(
      package: input.packageName,
      name: 'native.dart',
      file: library,
      linkMode: DynamicLoadingBundled(),
    ),
  );
  output.dependencies.addAll([root.resolve('go.mod'), root.resolve('go.sum')]);
  for (final dir in ['gui/native/', 'internal/']) {
    await for (final file in Directory.fromUri(root.resolve(dir)).list(recursive: true)) {
      if (file is File && !file.path.endsWith('_test.go')) {
        output.dependencies.add(file.uri);
      }
    }
  }
});
