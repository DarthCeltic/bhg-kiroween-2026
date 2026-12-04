param(
    [string]$AndroidSdkRoot = $env:ANDROID_HOME
)

$ErrorActionPreference = "Stop"

if ([string]::IsNullOrWhiteSpace($AndroidSdkRoot)) {
    throw "Set ANDROID_HOME or pass -AndroidSdkRoot to an installed Android SDK."
}

$projectRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
$buildTools = Join-Path $AndroidSdkRoot "build-tools\36.1.0"
$androidJar = Join-Path $AndroidSdkRoot "platforms\android-36\android.jar"
$manifest = Join-Path $projectRoot "app\src\main\AndroidManifest.xml"
$modelSource = Join-Path $projectRoot "app\src\main\java\com\bhg\syntheticapproval\DeviceApprovalContract.java"
$reviewModelSource = Join-Path $projectRoot "app\src\main\java\com\bhg\syntheticapproval\ApprovalReviewModel.java"
$adapterSource = Join-Path $projectRoot "app\src\main\java\com\bhg\syntheticapproval\SyntheticApprovalAdapter.java"
$testSource = Join-Path $projectRoot "app\src\test\java\com\bhg\syntheticapproval\DeviceApprovalContractTest.java"
$buildRoot = Join-Path $projectRoot "build"
$testClasses = Join-Path $buildRoot "test-classes"
$mainClasses = Join-Path $buildRoot "classes"
$dexDirectory = Join-Path $buildRoot "dex"
$baseApk = Join-Path $buildRoot "companion-base.apk"
$unsignedApk = Join-Path $buildRoot "bhg-synthetic-approval-unsigned.apk"
$javac = (Get-Command javac -ErrorAction Stop).Source
$java = (Get-Command java -ErrorAction Stop).Source
$jar = (Get-Command jar -ErrorAction Stop).Source
$jdkHome = Split-Path -Parent (Split-Path -Parent $javac)
$previousJavaHome = $env:JAVA_HOME

foreach ($path in @($manifest, $modelSource, $reviewModelSource, $adapterSource, $testSource, $androidJar,
        (Join-Path $buildTools "aapt2.exe"), (Join-Path $buildTools "d8.bat"),
        (Join-Path $buildTools "zipalign.exe"), (Join-Path $buildTools "aapt.exe"))) {
    if (!(Test-Path -LiteralPath $path)) { throw "Required Android build input is missing: $path" }
}
if (Select-String -LiteralPath $manifest -Pattern "uses-permission" -Quiet) {
    throw "The synthetic companion manifest must not request Android permissions."
}

$env:JAVA_HOME = $jdkHome
try {
    foreach ($directory in @($testClasses, $mainClasses, $dexDirectory)) {
        New-Item -ItemType Directory -Path $directory -Force | Out-Null
    }

    & $javac -encoding UTF-8 --release 8 -d $testClasses $modelSource $reviewModelSource $adapterSource $testSource
    if ($LASTEXITCODE -ne 0) { throw "JVM contract tests failed to compile with exit $LASTEXITCODE" }
    & $java -cp $testClasses "com.bhg.syntheticapproval.DeviceApprovalContractTest"
    if ($LASTEXITCODE -ne 0) { throw "JVM contract tests failed with exit $LASTEXITCODE" }

    $mainSources = @(Get-ChildItem -LiteralPath (Join-Path $projectRoot "app\src\main\java") -Filter "*.java" -Recurse |
        ForEach-Object { $_.FullName })
    & $javac -encoding UTF-8 --release 8 -classpath $androidJar -d $mainClasses @mainSources
    if ($LASTEXITCODE -ne 0) { throw "Android Java sources failed to compile with exit $LASTEXITCODE" }

    $aapt2 = Join-Path $buildTools "aapt2.exe"
    & $aapt2 link -o $baseApk -I $androidJar --manifest $manifest --min-sdk-version 26 `
        --target-sdk-version 36 --version-code 1 --version-name 0.1.0
    if ($LASTEXITCODE -ne 0) { throw "Android manifest packaging failed with exit $LASTEXITCODE" }

    $classFiles = @(Get-ChildItem -LiteralPath $mainClasses -Filter "*.class" -Recurse |
        ForEach-Object { $_.FullName })
    $d8Arguments = @("--min-api", "26", "--lib", $androidJar, "--output", $dexDirectory) + $classFiles
    & (Join-Path $buildTools "d8.bat") @d8Arguments
    if ($LASTEXITCODE -ne 0) { throw "Android DEX compilation failed with exit $LASTEXITCODE" }

    & $jar uf $baseApk -C $dexDirectory "classes.dex"
    if ($LASTEXITCODE -ne 0) { throw "DEX packaging failed with exit $LASTEXITCODE" }
    & (Join-Path $buildTools "zipalign.exe") -f -p 4 $baseApk $unsignedApk
    if ($LASTEXITCODE -ne 0) { throw "APK alignment failed with exit $LASTEXITCODE" }
    & (Join-Path $buildTools "zipalign.exe") -c -p 4 $unsignedApk
    if ($LASTEXITCODE -ne 0) { throw "APK alignment verification failed with exit $LASTEXITCODE" }

    $members = @(& $jar tf $unsignedApk)
    if ($LASTEXITCODE -ne 0 -or $members -notcontains "AndroidManifest.xml" -or $members -notcontains "classes.dex") {
        throw "Unsigned APK is missing its Android manifest or DEX payload."
    }
    & (Join-Path $buildTools "aapt.exe") dump badging $unsignedApk | Select-Object -First 1
    if ($LASTEXITCODE -ne 0) { throw "APK package metadata validation failed with exit $LASTEXITCODE" }
    Write-Output "Built unsigned Android package: $unsignedApk"
    Write-Output "No signing key, Android permission, network call, or device installation was used."
} finally {
    $env:JAVA_HOME = $previousJavaHome
}
