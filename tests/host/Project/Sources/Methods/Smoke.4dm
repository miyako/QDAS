//%attributes = {"invisible":true}
var $ignored : Integer
var $parameter; $name; $target : Text
var $folderPath; $original : Text
var $layout : Text
var $request; $result; $report; $document; $characteristic : Object
var $tool : cs.QDAS.Transfer
var $requestFile; $statusFile : 4D.File
var $renamedExecutable; $output : 4D.File
var $fixtures : 4D.Folder
var $invalid : Variant
var HOST_StatusFile : 4D.File
var HOST_Phase : Text
var HOST_PreviousHandler : Text
$ignored:=Get database parameter(User param value; $parameter)
If (Is Windows)
	$requestFile:=File($parameter; fk platform path)
Else
	$requestFile:=File($parameter; fk posix path)
End if
$request:=JSON Parse($requestFile.getText())
If (Is Windows)
	$statusFile:=File($request.status; fk platform path)
Else
	$statusFile:=File($request.status; fk posix path)
End if
$statusFile.setText("{\"success\":false,\"phase\":\"starting\"}")
HOST_StatusFile:=$statusFile
HOST_Phase:="constructor"
HOST_PreviousHandler:=Method called on error(ek local)
ON ERR CALL("Host_error"; ek local)
$target:="macOS-universal"
If (Is Windows)
	$target:="Windows-x64"
End if
$tool:=cs.QDAS.Transfer.new($target)
$report:=New object("success"; True; "finished"; False; "cases"; New collection)
$report.compiled:=$tool._cli.compiled
HOST_Phase:="renamed executable"
If (Is Windows)
	$renamedExecutable:=File($request.executable; fk platform path)
Else
	$renamedExecutable:=File($request.executable; fk posix path)
End if
$report.renamedExecutable:=cs.QDAS._Process.new().execute($renamedExecutable; New collection("--version"))
If (Not($report.renamedExecutable.ok))
	$report.success:=False
End if
HOST_Phase:="feature cases"
If ($request.expectCompiled#$report.compiled)
	$report.success:=False
End if
$fixtures:=$requestFile.parent.folder("Resources")
$report.cases.push($tool.read($fixtures.file("lines.dfq")))
$report.cases.push($tool.read($fixtures.file("fields.dfq"); New object("encoding"; "windows-1252")))
$report.cases.push($tool.read($fixtures.file("split.dfd"); New object("values"; $fixtures.file("split.dfx"))))
$report.cases.push($tool.inspect($fixtures.file("fields.dfq")))
$report.cases.push($tool.capabilities())
HOST_Phase:="round trip"
$report.roundTrips:=New collection
$document:=$report.cases[0].value.document
$original:=$report.cases[0].stdout
For each ($layout; New collection("fields"; "lines"))
	$output:=$requestFile.parent.file($layout+" 日本語 ' ; & output.dfq")
	$result:=$tool.write($document; $output; New object("layout"; $layout; "encoding"; "windows-1252"))
	If ($result.ok)
		$result:=$tool.read($output)
		$report.roundTrips.push(Position($original; $result.stdout; *)=1)
	Else
		$report.roundTrips.push($result)
	End if
End for each
$result:=$tool.write($document; $requestFile.parent.file("pair.dfd"); New object("values"; $requestFile.parent.file("pair.dfx"); "layout"; "lines"; "encoding"; "windows-1252"))
$result:=$tool.read($requestFile.parent.file("pair.dfd"); New object("values"; $requestFile.parent.file("pair.dfx")))
$report.roundTrips.push(Position($original; $result.stdout; *)=1)
HOST_Phase:="document built in 4D"
$characteristic:=New object("fields"; New object("K2001"; "1"; "K2002"; "直径"; "K2101"; 20.05); "measurements"; New collection)
$characteristic.measurements.push(New object("K0001"; 20.01; "K0004"; "12.03.2026/14:12:35"; "K0008"; 7))
$characteristic.measurements.push(New object("K0001"; Null))
$document:=New object("parts"; New collection(New object("fields"; New object("K1001"; "4711"; "K1002"; "軸受"))); "characteristics"; New collection($characteristic))
$output:=$requestFile.parent.file("built.dfq")
$report.built:=$tool.write($document; $output)
$report.builtRead:=$tool.read($output)
$report.noClobber:=$tool.write($document; $output)
$report.overwrite:=$tool.write($document; $output; New object("overwrite"; True))
$characteristic.measurements[0].K0001:="twenty"
$report.invalidDocument:=$tool.write($document; $requestFile.parent.file("never.dfq"))
$report.neverWritten:=Not($requestFile.parent.file("never.dfq").exists)
$report.malformed:=$tool.read($fixtures.file("malformed.dfq"))
$report.badOption:=$tool.read($output; New object("layout"; "lines"))
$report.missingInput:=$tool.read(Null)
$report.missingDocument:=$tool.write(Null; $output)
HOST_Phase:="character sets"
$report.shiftJIS:=New collection
For each ($invalid; New collection("Shift_JIS"; 17))
	$report.shiftJIS.push($tool.read($fixtures.file("shift_jis.dfq"); New object("encoding"; $invalid; "date-order"; "dmy"; "empty-position"; "clear")))
End for each
$document:=$report.shiftJIS[0].value.document
$output:=$requestFile.parent.file("sjis 日本語.dfq")
$report.shiftJISWrite:=$tool.write($document; $output; New object("encoding"; "Shift_JIS"; "date-order"; "ymd"))
$report.shiftJISAgain:=$tool.read($output; New object("encoding"; "Shift_JIS"))
$report.shiftJISNoClobber:=$tool.write($document; $output; New object("encoding"; "Shift_JIS"))
$report.shiftJISPair:=$tool.write($document; $requestFile.parent.file("sjis.dfd"); New object("encoding"; "Shift_JIS"; "values"; $requestFile.parent.file("sjis.dfx")))
$report.shiftJISPairRead:=$tool.read($requestFile.parent.file("sjis.dfd"); New object("encoding"; "Shift_JIS"; "values"; $requestFile.parent.file("sjis.dfx")))
$unmappableDocument:=OB Copy($document)
$unmappableDocument.characteristics[0].fields.K2002:="한국어"
$report.unmappable:=$tool.write($unmappableDocument; $requestFile.parent.file("never.dfq"); New object("encoding"; "Shift_JIS"))
$report.neverConverted:=Not($requestFile.parent.file("never.dfq").exists)
$report.badEncodings:=New collection
For each ($invalid; New collection("no-such-charset"; "UTF-32"; True))
	$report.badEncodings.push($tool.read($fixtures.file("shift_jis.dfq"); New object("encoding"; $invalid)))
End for each
HOST_Phase:="regional date order"
$report.systemDateOrder:=$tool.systemDateOrder()
$report.systemDate:=$tool.read($fixtures.file("lines.dfq"); New object("date-order"; "system"))
$result:=$tool.version()
$report.version:=$result
If (Not($result.ok))
	$report.success:=False
Else
	If ($result.value.version#"21.0.1")
		$report.success:=False
	End if
End if
HOST_Phase:="missing executable"
$result:=cs.QDAS._CLI.new("missing-cli"; $target).execute(New collection("--version"))
$report.missing:=$result
If ($result.error.code#"missing_executable")
	$report.success:=False
End if
$result:=cs.QDAS.Transfer.new("unsupported-arm-target").version()
$report.unsupported:=$result
If ($result.error.code#"unsupported_architecture")
	$report.success:=False
End if
HOST_Phase:="launch failure"
$result:=cs.QDAS._Process.new().execute($requestFile; New collection)
$report.launch:=$result
If ($result.error.code#"launch_failed")
	$report.success:=False
End if
HOST_Phase:="malformed protocol"
$result:=$tool._decode(New object("ok"; True; "stdout"; "not json"; "stderr"; ""; "exitCode"; 0); "version")
$report.protocol:=$result
If ($result.error.code#"invalid_protocol")
	$report.success:=False
End if
$report.protocolTypes:=New collection
For each ($name; New collection("{\"protocol\":true,\"version\":\"invalid\"}"; "{\"protocol\":false,\"version\":\"invalid\"}"))
	$result:=$tool._decode(New object("ok"; True; "stdout"; $name; "stderr"; ""; "exitCode"; 0); "version")
	$report.protocolTypes.push($result)
	If ($result.ok | ($result.error.code#"invalid_protocol"))
		$report.success:=False
	End if
End for each
$result:=$tool._decode(New object("ok"; True; "stdout"; "{\"protocol\":null,\"version\":\"invalid\"}"; "stderr"; ""; "exitCode"; 0); "version")
$report.protocolNull:=$result
If ($result.ok | ($result.error.code#"invalid_protocol"))
	$report.success:=False
End if
$report.protocolScalars:=New collection
For each ($name; New collection("true"; "false"; "null"; "1"; "[]"))
	$result:=$tool._decode(New object("ok"; True; "stdout"; $name; "stderr"; ""; "exitCode"; 0); "version")
	$report.protocolScalars.push($result)
	If ($result.ok | ($result.error.code#"invalid_protocol"))
		$report.success:=False
	End if
End for each
HOST_Phase:="File argument"
$report.fileArgument:=cs.QDAS._CLI.new("qdas-cli"; $target).execute(New collection("inspect"; "--input"; $fixtures.file("fields.dfq")))
$report.rejectedArguments:=New collection
HOST_Phase:="scalar arguments"
For each ($invalid; New collection(123; 1.25; True; False; Null; Current date; Current time; New collection; New object))
	$result:=cs.QDAS._Process.new().execute($requestFile; New collection($invalid))
	$report.rejectedArguments.push(New object("type"; Value type($invalid); "result"; $result))
	If ($result.ok | ($result.error.code#"invalid_argument"))
		$report.success:=False
	End if
End for each
$report.rejectedNul:=New collection
HOST_Phase:="NUL arguments"
For each ($name; New collection(Char(0)+"prefix"; "middle"+Char(0)+"suffix"; "trailing"+Char(0)))
	$result:=cs.QDAS._Process.new().execute($requestFile; New collection($name))
	$report.rejectedNul.push($result)
	If ($result.ok | ($result.error.code#"invalid_argument"))
		$report.success:=False
	End if
End for each
$report.missingFile:=cs.QDAS._Process.new().execute(Null; New collection)
$report.missingArguments:=cs.QDAS._Process.new().execute($requestFile; Null)
If ($report.missingFile.ok | ($report.missingFile.error.code#"invalid_argument"))
	$report.success:=False
End if
If ($report.missingArguments.ok | ($report.missingArguments.error.code#"invalid_argument"))
	$report.success:=False
End if
HOST_Phase:="Folder argument"
// An unknown argument is echoed in the error, which proves the native quoting
$report.folderArgument:=cs.QDAS._CLI.new("qdas-cli"; $target).execute(New collection("read"; $requestFile.parent))
$folderPath:=$requestFile.parent.path
If (Is Windows)
	$folderPath:=$requestFile.parent.platformPath
End if
$report.folderRoundTrip:=(JSON Parse($report.folderArgument.stderr).error.argument=$folderPath)
$report.finished:=True
ON ERR CALL(HOST_PreviousHandler; ek local)
$statusFile.setText(JSON Stringify($report))
HOST_StatusFile:=Null
HOST_Phase:=""
HOST_PreviousHandler:=""
QUIT 4D
