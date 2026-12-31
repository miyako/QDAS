property _cli : cs._CLI

Class constructor($target : Text)
	This._cli:=cs._CLI.new("qdas-cli"; $target)

Function version()->$result : Object
	$result:=This._invoke(New collection("--version"); "version")

Function capabilities()->$result : Object
	$result:=This._invoke(New collection("capabilities"); "capabilities")

Function read($input : Variant; $options : Variant)->$result : Object
	$result:=This._load("read"; $input; $options)

	// Same result as read, without the measurements themselves
Function inspect($input : Variant; $options : Variant)->$result : Object
	$result:=This._load("inspect"; $input; $options)

Function write($document : Variant; $output : Variant; $options : Variant)->$result : Object
	var $request : Object
	var $folder : 4D.Folder
	var $file : 4D.File
	var $previous : Text
	var $arguments; $errors : Collection
	var CLI_LastErrors : Collection
	If (Value type($document)#Is object)
		return This._argumentError("Document must be an Object")
	End if
	$request:=This._request("write"; $output; $options)
	If (Not($request.ok))
		return $request
	End if
	// A document does not fit on a command line, so it travels in a private file
	$folder:=This._workFolder()
	$file:=$folder.file("document.json")
	$previous:=Method called on error(ek local)
	CLI_LastErrors:=Null
	ON ERR CALL("_CaptureError"; ek local)
	$folder.create()
	$file.setText(JSON Stringify($document); "UTF-8")
	ON ERR CALL($previous; ek local)
	$errors:=CLI_LastErrors
	CLI_LastErrors:=Null
	If (($errors#Null) | Not($file.exists))
		This._discard($folder)
		$result:=This._argumentError("Document could not be serialized")
		$result.error.details:=$errors
		return $result
	End if
	$arguments:=New collection("write"; "--document"; $file).combine($request.arguments)
	If ($request.charset=Null)
		$arguments.push("--output"; $request.path)
		If ($request.values#"")
			$arguments.push("--values"; $request.values)
		End if
		If ($request.overwrite)
			$arguments.push("--overwrite")
		End if
		$result:=This._invoke($arguments; "write")
	Else
		$result:=This._writeCharset($request; $arguments; $folder)
	End if
	This._discard($folder)

	// Order of day, month and year in the regional settings: dmy, mdy or ymd
Function systemDateOrder()->$order : Text
	var $month; $year : Text
	GET SYSTEM FORMAT(Short date month position; $month)
	GET SYSTEM FORMAT(Short date year position; $year)
	Case of
		: ($year="1")
			$order:="ymd"
		: ($month="1")
			$order:="mdy"
		Else
			$order:="dmy"
	End case

Function _load($command : Text; $input : Variant; $options : Variant)->$result : Object
	var $request : Object
	var $folder : 4D.Folder
	var $arguments : Collection
	var $message : Text
	$request:=This._request($command; $input; $options)
	If (Not($request.ok))
		return $request
	End if
	$arguments:=New collection($command).combine($request.arguments)
	If ($request.charset=Null)
		$arguments.push("--input"; $request.path)
		If ($request.values#"")
			$arguments.push("--values"; $request.values)
		End if
		return This._invoke($arguments; $command)
	End if
	// 4D converts the character set; the executable then reads UTF-8
	$folder:=This._workFolder()
	$folder.create()
	$message:=This._recode(This._file($request.path); $request.charset; $folder.file("input"); "UTF-8")
	$arguments.push("--encoding"; "utf-8"; "--input"; $folder.file("input"))
	If (($message="") & ($request.values#""))
		$message:=This._recode(This._file($request.values); $request.charset; $folder.file("values"); "UTF-8")
		$arguments.push("--values"; $folder.file("values"))
	End if
	If ($message="")
		$result:=This._invoke($arguments; $command)
		If ($result.ok)
			$result.value.encoding:=$request.charset
		End if
	Else
		$result:=This._conversionError($message)
	End if
	This._discard($folder)

	// The executable writes UTF-8, 4D converts it, the executable publishes it
Function _writeCharset($request : Object; $arguments : Collection; $folder : 4D.Folder)->$result : Object
	var $placed : Object
	var $place : Collection
	var $message : Text
	If ($request.values="")
		$arguments.push("--output"; $folder.file("plain.dfq"))
	Else
		$arguments.push("--output"; $folder.file("plain.dfd"); "--values"; $folder.file("plain.dfx"))
	End if
	$result:=This._invoke($arguments.concat(New collection("--encoding"; "utf-8")); "write")
	If (Not($result.ok))
		return $result
	End if
	$place:=New collection("place"; "--source"; $folder.file("output"); "--output"; $request.path)
	If ($request.values="")
		$message:=This._recode($folder.file("plain.dfq"); "UTF-8"; $folder.file("output"); $request.charset)
	Else
		$message:=This._recode($folder.file("plain.dfd"); "UTF-8"; $folder.file("output"); $request.charset)
		If ($message="")
			$message:=This._recode($folder.file("plain.dfx"); "UTF-8"; $folder.file("values"); $request.charset)
		End if
		$place.push("--values-source"; $folder.file("values"); "--values"; $request.values)
	End if
	If ($message#"")
		return This._conversionError($message)
	End if
	If ($request.overwrite)
		$place.push("--overwrite")
	End if
	$placed:=This._invoke($place; "place")
	If (Not($placed.ok))
		return $placed
	End if
	$result.value.encoding:=$request.charset
	$result.value.bytes:=$placed.value.bytes

	// Converts a file; returns an error message, or empty Text on success
Function _recode($source : 4D.File; $from : Variant; $target : 4D.File; $to : Variant)->$message : Text
	var $input; $output : Blob
	var $text : Text
	var $previous : Text
	var $errors : Collection
	var CLI_LastErrors : Collection
	$message:="File could not be converted"
	$previous:=Method called on error(ek local)
	CLI_LastErrors:=Null
	ON ERR CALL("_CaptureError"; ek local)
	If (Not($source.exists))
		$message:="File not found: "+$source.path
	Else
		$input:=$source.getContent()
		If (This._hasBOM($input))
			$from:="UTF-8"  // Convert to text then follows the byte order mark
		End if
		$text:=Convert to text($input; $from)
		If ((OK=1) & (Position(Char(0xFFFD); $text; *)>0))
			$message:="File is not valid in the character set"
			OK:=0
		End if
		If (OK=1)
			CONVERT FROM TEXT($text; $to; $output)
			If (OK=1)
				// The commands do not report characters the character set lacks
				If (This._sameText($text; Convert to text($output; $to)))
					$target.setContent($output)
					If ($target.exists)
						$message:=""
					End if
				Else
					$message:="Text contains characters that do not exist in the character set"
				End if
			End if
		End if
	End if
	ON ERR CALL($previous; ek local)
	$errors:=CLI_LastErrors
	CLI_LastErrors:=Null
	If (($errors#Null) & ($message=""))
		$message:="File could not be converted"
	End if

Function _hasBOM($blob : Blob)->$found : Boolean
	If (BLOB size($blob)>=2)
		$found:=(($blob{0}=0x00FF) & ($blob{1}=0x00FE)) | (($blob{0}=0x00FE) & ($blob{1}=0x00FF))
	End if
	If (BLOB size($blob)>=3)
		$found:=$found | (($blob{0}=0x00EF) & ($blob{1}=0x00BB) & ($blob{2}=0x00BF))
	End if

Function _sameText($a : Text; $b : Text)->$same : Boolean
	// Position with * compares character codes; = ignores case and accents
	$same:=(Length($a)=Length($b)) & ((Length($a)=0) | (Position($a; $b; *)=1))

	// Resolves an encoding option to a CLI name (native) or a 4D character set
Function _encoding($value : Variant)->$result : Object
	var $name; $probe : Text
	var $blob : Blob
	var $i : Integer
	var $safe : Boolean
	var $previous : Text
	var CLI_LastErrors : Collection
	Case of
		: (Value type($value)=Is text)
			$name:=Lowercase($value)
		: ((Value type($value)=Is real) | (Value type($value)=Is longint))
			$name:=String($value)
		Else
			return This._argumentError("encoding must be Text or a MIBEnum Number")
	End case
	$result:=New object("ok"; True; "native"; ""; "charset"; Null)
	Case of
		: (($name="auto") | ($name="windows-1252") | ($name="utf-8") | ($name="utf-16le") | ($name="utf-16be"))
			$result.native:=$name
		: ($name="106")
			$result.native:="utf-8"
		: ($name="1013")
			$result.native:="utf-16be"
		: (($name="1014") | ($name="1015") | ($name="utf-16"))
			$result.native:="utf-16le"
		: ($name="2252")
			$result.native:="windows-1252"
		Else
			// The separators 0x0F and 0x14 must survive as single bytes
			$probe:="K0100/1 #"+Char(15)+Char(20)+Char(13)+Char(10)
			$previous:=Method called on error(ek local)
			CLI_LastErrors:=Null
			ON ERR CALL("_CaptureError"; ek local)
			CONVERT FROM TEXT($probe; $value; $blob)
			$safe:=(OK=1) & (BLOB size($blob)=Length($probe))
			ON ERR CALL($previous; ek local)
			$safe:=$safe & (CLI_LastErrors=Null)
			CLI_LastErrors:=Null
			If ($safe)
				For ($i; 1; Length($probe))
					$safe:=$safe & ($blob{$i-1}=Character code($probe[[$i]]))
				End for
			End if
			If (Not($safe))
				return This._argumentError("Unknown or unsuitable encoding: "+$name)
			End if
			$result.charset:=$value
	End case

Function _file($path : Text)->$file : 4D.File
	If (Is Windows)
		$file:=File($path; fk platform path)
	Else
		$file:=File($path; fk posix path)
	End if

Function _workFolder()->$folder : 4D.Folder
	$folder:=Folder(Temporary folder; fk platform path).folder("qdas-"+Generate UUID)

Function _discard($folder : 4D.Folder)
	If ($folder.exists)
		$folder.delete(Delete with contents)
	End if

Function _conversionError($message : Text)->$result : Object
	$result:=New object("ok"; False; "failureKind"; "conversion"; "error"; New object("code"; "encoding"; "message"; $message))

Function _invoke($arguments : Collection; $command : Text)->$result : Object
	$result:=This._decode(This._cli.execute($arguments); $command)

Function _argumentError($message : Text)->$result : Object
	$result:=New object("ok"; False; "failureKind"; "argument"; "error"; New object("code"; "invalid_argument"; "message"; $message))

Function _path($value : Variant)->$result : Object
	var $path : Text
	Case of
		: (Value type($value)=Is text)
			$path:=$value
		: (Value type($value)=Is object)
			If (Not(OB Instance of($value; 4D.File)))
				return This._argumentError("Paths must be Text or File")
			End if
			$path:=File($value.platformPath; fk platform path).path
			If (Is Windows)
				$path:=$value.platformPath
			End if
		Else
			return This._argumentError("Paths must be Text or File")
	End case
	If (($path="") | (Position(Char(0); $path; *)>0))
		return This._argumentError("Paths must be nonempty and contain no NUL")
	End if
	$result:=New object("ok"; True; "path"; $path)

	// Validates everything the caller passed; launches nothing
Function _request($command : Text; $file : Variant; $options : Variant)->$result : Object
	var $args; $allowed : Collection
	var $key; $word : Text
	var $value : Variant
	var $path; $encoding : Object
	$path:=This._path($file)
	If (Not($path.ok))
		return $path
	End if
	If ($command="write")
		$allowed:=New collection("values"; "encoding"; "date-order"; "layout"; "overwrite")
	Else
		$allowed:=New collection("values"; "encoding"; "date-order"; "empty-position"; "max-input-bytes")
	End if
	// The regional order is used only where the file itself does not decide
	$args:=New collection("--default-date-order"; This.systemDateOrder())
	$result:=New object("ok"; True; "path"; $path.path; "values"; ""; "charset"; Null; "overwrite"; False; "arguments"; $args)
	If (Value type($options)=Is undefined)
		return $result
	End if
	If ($options=Null)
		return $result
	End if
	If (Value type($options)#Is object)
		return This._argumentError("Options must be an Object")
	End if
	For each ($key; OB Keys($options))
		If ($allowed.indexOf($key)<0)
			return This._argumentError("Unsupported option for "+$command+": "+$key)
		End if
		$value:=$options[$key]
		Case of
			: ($key="values")
				$path:=This._path($value)
				If (Not($path.ok))
					return $path
				End if
				$result.values:=$path.path
			: ($key="encoding")
				$encoding:=This._encoding($value)
				If (Not($encoding.ok))
					return $encoding
				End if
				If ($encoding.charset=Null)
					$args.push("--encoding"; $encoding.native)
				Else
					$result.charset:=$encoding.charset
				End if
			: ($key="overwrite")
				If (Value type($value)#Is boolean)
					return This._argumentError("overwrite must be Boolean")
				End if
				$result.overwrite:=$value
			: ($key="max-input-bytes")
				If ((Value type($value)#Is real) & (Value type($value)#Is longint))
					return This._argumentError("max-input-bytes must be a Number")
				End if
				$args.push("--max-input-bytes"; JSON Stringify($value))
			Else
				If (Value type($value)#Is text)
					return This._argumentError($key+" must be Text")
				End if
				$word:=Lowercase($value)
				If (($key="date-order") & ($word="system"))
					$word:=This.systemDateOrder()
				End if
				$args.push("--"+$key; $word)
		End case
	End for each

Function _protocolError($result : Object; $message : Text)->$decoded : Object
	$result.ok:=False
	$result.failureKind:="protocol"
	$result.error:=New object("code"; "invalid_protocol"; "message"; $message)
	$decoded:=$result

Function _decode($result : Object; $command : Text)->$decoded : Object
	var $payload : Variant
	var $previous; $stream : Text
	var $parseErrors : Collection
	var CLI_LastErrors : Collection
	var $failed : Boolean
	$failed:=Not($result.ok)
	If ($failed)
		If ($result.error.code#"cli_error")
			$result.failureKind:="process"
			return $result
		End if
		$stream:=$result.stderr
	Else
		$stream:=$result.stdout
	End if
	$previous:=Method called on error(ek local)
	CLI_LastErrors:=Null
	ON ERR CALL("_CaptureError"; ek local)
	$payload:=JSON Parse($stream)
	ON ERR CALL($previous; ek local)
	$parseErrors:=CLI_LastErrors
	CLI_LastErrors:=Null
	If (($parseErrors#Null) | (Value type($payload)#Is object))
		return This._protocolError($result; "CLI response must be a JSON object")
	End if
	If ((Value type($payload.protocol)#Is real) & (Value type($payload.protocol)#Is longint))
		return This._protocolError($result; "Unsupported CLI protocol version")
	End if
	If ($payload.protocol#1)
		return This._protocolError($result; "Unsupported CLI protocol version")
	End if
	If ($failed)
		If (Value type($payload.error)#Is object)
			return This._protocolError($result; "Missing converter error")
		End if
		If ((Value type($payload.error.code)#Is text) | (Value type($payload.error.message)#Is text))
			return This._protocolError($result; "Invalid converter error")
		End if
		$result.failureKind:="converter"
		$result.error:=$payload.error
		return $result
	End if
	Case of
		: ($command="version")
			If (Value type($payload.version)#Is text)
				return This._protocolError($result; "Missing CLI version")
			End if
		: ($command="capabilities")
			If ((Value type($payload.encodings)#Is collection) | (Value type($payload.layouts)#Is collection))
				return This._protocolError($result; "Invalid capabilities")
			End if
		: (($command="read") | ($command="inspect"))
			If ((Value type($payload.document)#Is object) | (Value type($payload.diagnostics)#Is collection))
				return This._protocolError($result; "Missing document")
			End if
			If ((Value type($payload.document.parts)#Is collection) | (Value type($payload.document.characteristics)#Is collection))
				return This._protocolError($result; "Invalid document")
			End if
		: (($command="write") | ($command="place"))
			If ((Value type($payload.bytes)#Is real) & (Value type($payload.bytes)#Is longint))
				return This._protocolError($result; "Missing write result")
			End if
		Else
			return This._protocolError($result; "Unknown response operation")
	End case
	$result.value:=$payload
	$decoded:=$result
