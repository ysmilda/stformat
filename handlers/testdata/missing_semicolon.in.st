// A forgotten ';' ends the statement at the line break, so the next line is
// not joined onto it and the rest of the file is laid out as usual.
FUNCTION_BLOCK FB_MissingSemicolon
VAR
    nCount : INT;
    nLimit : INT
    bDone : BOOL;
    fbTimer : TON
    aValues : ARRAY[0..9] OF INT
    sName : STRING(80)
    nStart : INT := 5
    nLast : INT;
END_VAR

nCount := nCount + 1
nLimit := 10;
fbTimer(IN := TRUE, PT := T#1S)
bDone := fbTimer.Q;

IF nCount > nLimit THEN
    nCount := 0
    bDone := TRUE;
ELSE
    aValues[nCount] := nCount
END_IF

CASE nCount OF
    1: nLimit := 1
    2: nLimit := 2
    E_State.Idle: nLimit := 3;
END_CASE

FOR nCount := 0 TO 9 DO
    aValues[nCount] := 0
    sName := 'loop'
END_FOR

IF bDone THEN
    RETURN
END_IF

nCount := 1
lblRetry: nLimit := 2;
nCount := nCount
    + nLimit;
THIS^.nLast := nCount
nCount := 2 nLimit := 3;
bDone := FALSE
END_FUNCTION_BLOCK
