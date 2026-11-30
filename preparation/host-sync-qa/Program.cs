using YikaiLocal;
using System.Text.Json;

static void Check(bool actual,bool expected,string name)
{
    if(actual!=expected)throw new Exception($"FAIL {name}: expected {expected}, got {actual}");
    Console.WriteLine("PASS "+name);
}

var settings=new Settings{Sites=[new Site{Domain="a.yikai"},new Site{Domain="b.yikai"}]};
const string synced="127.0.0.1 localhost\r\n\r\n# BEGIN YIKAI LOCAL\r\n127.0.0.1 a.yikai\r\n127.0.0.1 b.yikai\r\n# END YIKAI LOCAL\r\n";
Check(Runtime.HostsSyncRequired(settings,synced),false,"unchanged managed block needs no elevation");
Check(Runtime.HostsSyncRequired(settings,synced.Replace("a.yikai\r\n127.0.0.1 b.yikai","B.YIKAI\r\n127.0.0.1 A.YIKAI")),false,"domain order and casing do not force elevation");
Check(Runtime.HostsSyncRequired(settings,synced.Replace("127.0.0.1 a.yikai","127.0.0.1    a.yikai")),false,"extra spacing does not force elevation");
Check(Runtime.HostsSyncRequired(settings,synced.Replace("127.0.0.1 b.yikai\r\n","")),true,"new project requires sync");
Check(Runtime.HostsSyncRequired(settings,synced.Replace("# END YIKAI LOCAL","127.0.0.1 old.yikai\r\n# END YIKAI LOCAL")),true,"removed project requires cleanup");
Check(Runtime.HostsSyncRequired(settings,"127.0.0.1 localhost\r\n127.0.0.1 a.yikai\r\n127.0.0.1 b.yikai\r\n"),false,"existing manual mappings need no elevation");
Check(Runtime.HostsSyncRequired(settings,"127.0.0.1 a.yikai\r\n"),true,"missing manual mapping requires sync");
Check(Runtime.HostsSyncRequired(settings,synced+synced),true,"duplicate managed blocks require cleanup");

// .localhost 项目由浏览器解析到本机，不写 hosts，也不触发提权。
var withLocal=new Settings{Sites=[new Site{Domain="a.yikai"},new Site{Domain="b.yikai"},new Site{Domain="new.localhost"}]};
Check(Runtime.HostsSyncRequired(withLocal,synced),false,"new .localhost project needs no elevation");
Check(Runtime.HostsSyncRequired(new Settings{Sites=[new Site{Domain="only.localhost"}]},"127.0.0.1 localhost\r\n"),false,".localhost-only list without a managed block needs no elevation");
Check(Runtime.HostsSyncRequired(withLocal,synced.Replace("# END YIKAI LOCAL","127.0.0.1 new.localhost\r\n# END YIKAI LOCAL")),true,"stale .localhost line in the managed block is cleaned up");
Check(Settings.NeedsHosts("demo.localhost"),false,".localhost skips hosts");
Check(Settings.NeedsHosts("demo.yikai"),true,".yikai still uses hosts");
Check(Settings.ValidDomain("demo"+Settings.DefaultSuffix),true,"default suffix is a valid domain");

if(args.Length==1)
{
    var current=JsonSerializer.Deserialize<Settings>(File.ReadAllText(args[0]),Settings.Json)??throw new Exception("Invalid panel settings");
    Check(Runtime.HostsSyncRequired(current),false,"current machine hosts already match the project list");
}
