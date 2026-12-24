param([switch]$Test)
$ErrorActionPreference='Stop'
$src=$PSScriptRoot
$root=Split-Path $src
$fx="$env:windir\Microsoft.NET\Framework64\v4.0.30319"
$meta="$env:windir\System32\WinMetadata"
$gac="$env:windir\Microsoft.NET\assembly\GAC_MSIL"
$refs=@('System.Drawing.dll','System.Web.Extensions.dll','System.IO.Compression.dll','System.Windows.Forms.dll',"$fx\System.Runtime.WindowsRuntime.dll")
foreach ($n in 'System.Runtime','System.Runtime.InteropServices.WindowsRuntime') {
    $refs+=(Get-ChildItem "$gac\$n\v4.0_4.0.0.0__*\$n.dll" | Select-Object -First 1).FullName
}
foreach($n in 'Foundation','Graphics','Storage','System','UI','Devices','Media','ApplicationModel','Security','Data','Globalization','Networking'){
    $refs+="$meta\Windows.$n.winmd"
}
$refs+="$fx\WPF\UIAutomationClient.dll","$fx\WPF\UIAutomationTypes.dll","$fx\WPF\WindowsBase.dll"
$opts=@('/nologo','/platform:x64','/optimize+','/codepage:65001','/warn:4')
if ($Test){$opts+='/define:TEST','/target:exe','/main:SelfTest',"/out:$root\SelfTest.exe"}
else {$opts+='/target:winexe',"/out:$root\MaaEndFailureReporter.exe"}
$opts+=@($refs|ForEach-Object {"/reference:$_"})
$opts+=@(Get-ChildItem "$src\*.cs" | ForEach-Object {$_.FullName})
& "$fx\csc.exe" @opts
if($LASTEXITCODE -ne 0){throw 'Build failed'}
