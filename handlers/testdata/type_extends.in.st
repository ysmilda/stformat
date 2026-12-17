TYPE RPCARG_TileFiducial
	EXTENDS RPCARG_HalconCall : STRUCT
		arguments : CMDIN_HalconTileFiducial;
	END_STRUCT
END_TYPE

type ST_Child extends Lib.ST_Base:
struct
x: int;
end_struct
end_type

type internal ST_Hidden
extends ST_Base
: struct
x: int;
end_struct
end_type
