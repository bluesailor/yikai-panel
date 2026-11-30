<?php
declare(strict_types=1);
if(PHP_SAPI!=='cli'){http_response_code(404);exit;}
// Parse database constants as text for port/password synchronization. Never execute site PHP.
function definitions(string $text):array{
    $tokens=token_get_all($text);$parts=[];$offset=0;
    foreach($tokens as $token){$value=is_array($token)?$token[1]:$token;if(!is_array($token)||!in_array($token[0],[T_WHITESPACE,T_COMMENT,T_DOC_COMMENT],true))$parts[]=['text'=>$value,'start'=>$offset,'end'=>$offset+strlen($value)];$offset+=strlen($value);}
    $result=[];
    for($i=0;$i<count($parts)-5;$i++){
        if(strtolower($parts[$i]['text'])!=='define'||$parts[$i+1]['text']!=='('||$parts[$i+3]['text']!==',')continue;
        $key=literal($parts[$i+2]['text']);if($key===null)continue;$j=$i+4;$depth=0;
        for(;$j<count($parts);$j++){if($parts[$j]['text']==='(')$depth++;if($parts[$j]['text']===')'){if($depth===0)break;$depth--;}}
        if($j>=count($parts))continue;$start=$parts[$i+4]['start'];$end=$parts[$j]['start'];$raw=trim(substr($text,$start,$end-$start));
        $result[$key]=['statementStart'=>$parts[$i]['start'],'start'=>$start,'length'=>$end-$start,'raw'=>$raw,'value'=>literal($raw)];
    }return $result;
}
function literal(string $text):?string{
    $text=trim($text);if(ctype_digit($text))return $text;
    if(strlen($text)<2||!in_array($text[0],["'",'"'],true)||substr($text,-1)!==$text[0])return null;
    $body=substr($text,1,-1);
    if($text[0]==="'"){if(preg_match("/(?<!\\\\)(?:\\\\\\\\)*'/",$body))return null;return str_replace(["\\'","\\\\"],["'","\\"],$body);}
    if(str_contains($body,'$')||str_contains($body,'"'))return null;return stripcslashes($body);
}
function inspect(string $folder):array{
    $cms=is_file($folder.'/config/config.php')&&is_file($folder.'/includes/init.php');$wp=is_file($folder.'/wp-config.php');$file=$cms?'config/config.php':($wp?'wp-config.php':'');
    $out=['kind'=>$cms?'yikaicms':($wp?'wordpress':'generic'),'configFile'=>$file,'driver'=>'unknown','host'=>'127.0.0.1','port'=>3306,'name'=>'','user'=>'root','password'=>'','sqlitePath'=>''];
    if($file==='')return $out;
    $defs=definitions((string)file_get_contents($folder.'/'.$file));$get=static fn(string $key):?string=>$defs[$key]['value']??null;
    $driver=$cms?($get('DB_DRIVER')??'mysql'):'mysql';
    if($driver==='sqlite'){
        $path=$get('DB_PATH');if($path===null&&preg_match('/^ROOT_PATH\s*\.\s*(.+)$/s',$defs['DB_PATH']['raw']??'',$m))$path=$folder.(literal($m[1])??'');
        if($path!==null&&is_file($path)){$out['driver']='sqlite';$out['sqlitePath']=$path;}return $out;
    }
    $password=$get($cms?'DB_PASS':'DB_PASSWORD');$name=$get('DB_NAME');$user=$get('DB_USER');$host=$get('DB_HOST');
    if($password===null||$name===null||$user===null||$host===null)return $out;
    $port=(int)($get('DB_PORT')??3306);if(preg_match('/^([^:]+):(\d+)$/',$host,$m)){$host=$m[1];$port=(int)$m[2];}
    return array_merge($out,['driver'=>'mysql','host'=>$host==='localhost'?'127.0.0.1':$host,'port'=>$port,'name'=>$name,'user'=>$user,'password'=>$password]);
}
