using System.Net;
using System.Text.Json;
using YikaiLocal;

static void Check(bool condition,string name)
{
    if(!condition)throw new Exception("FAIL "+name);
    Console.WriteLine("PASS "+name);
}

static SiteUpdateResult Cms(string body)
{
    using var json=JsonDocument.Parse(body);
    return SiteUpdates.ParseYikaiCms("1.19.9",json.RootElement);
}

static SiteUpdateResult Wp(string body)
{
    using var json=JsonDocument.Parse(body);
    return SiteUpdates.ParseWordPress("6.8.0",json.RootElement);
}

Check(Cms("""{"code":0,"data":{"has_update":true,"latest_version":"1.20.1","upgrade_access":{"allowed":true}}}""").State==SiteUpdateState.Available,"YikaiCMS available");
Check(Cms("""{"code":0,"data":{"has_update":false,"latest_version":"1.19.9","upgrade_access":{"allowed":true}}}""").State==SiteUpdateState.Current,"YikaiCMS current");
Check(Cms("""{"code":0,"data":{"has_update":false,"latest_version":"1.19.9","upgrade_access":{"allowed":false}}}""").State==SiteUpdateState.Restricted,"YikaiCMS denied is not current");
Check(Wp("""{"offers":[{"response":"upgrade","current":"6.8.3","version":"6.8.3"}]}""").LatestVersion=="6.8.3","WordPress upgrade offer");
Check(Wp("""{"offers":[{"response":"latest","current":"6.8.0"}]}""").State==SiteUpdateState.Current,"WordPress current offer");
using(var equivalent=JsonDocument.Parse("""{"offers":[{"response":"upgrade","current":"6.8.0"}]}"""))
    Check(SiteUpdates.ParseWordPress("6.8",equivalent.RootElement).State==SiteUpdateState.Current,"equivalent WordPress version segments");
try{Wp("""{"offers":[]}""");throw new Exception("FAIL empty WordPress response accepted");}catch(InvalidDataException){Console.WriteLine("PASS empty WordPress response rejected");}

var root=Path.Combine(Path.GetTempPath(),"yikai-site-update-qa-"+Guid.NewGuid().ToString("N"));
try
{
    var cms=Path.Combine(root,"cms");Directory.CreateDirectory(Path.Combine(cms,"config"));
    File.WriteAllText(Path.Combine(cms,"config","version.php"),"<?php define('CMS_VERSION', '1.19.9');");
    Check(SiteUpdates.Detect(cms)==new SiteInstallation("YikaiCMS","1.19.9"),"local YikaiCMS version detected");
    var wp=Path.Combine(root,"wp");Directory.CreateDirectory(Path.Combine(wp,"wp-admin"));Directory.CreateDirectory(Path.Combine(wp,"wp-includes"));
    File.WriteAllText(Path.Combine(wp,"wp-admin","index.php"),"<?php");
    File.WriteAllText(Path.Combine(wp,"wp-includes","version.php"),"<?php $wp_version = '6.8.0';");
    Check(SiteUpdates.Detect(wp)==new SiteInstallation("WordPress","6.8.0"),"local WordPress version detected");
    Check(SiteUpdates.Detect(root)==null,"unrelated folder ignored");
    using var client=new HttpClient(new FixtureHandler());
    var cmsResult=await SiteUpdates.CheckAsync(new SiteInstallation("YikaiCMS","1.19.9"),"example.yikai","zh","8.2",client,CancellationToken.None);
    Check(cmsResult.State==SiteUpdateState.Restricted,"CMS request uses domain and respects access decision");
    var wpResult=await SiteUpdates.CheckAsync(new SiteInstallation("WordPress","6.8.0"),"example.yikai","en","8.2",client,CancellationToken.None);
    Check(wpResult.State==SiteUpdateState.Available,"WordPress request uses official API");
}
finally{if(Directory.Exists(root))Directory.Delete(root,true);}

sealed class FixtureHandler:HttpMessageHandler
{
    protected override Task<HttpResponseMessage> SendAsync(HttpRequestMessage request,CancellationToken token)
    {
        var url=request.RequestUri?.ToString()??"";
        if(url.StartsWith("https://update.yikaicms.com/api/update/check.php?",StringComparison.Ordinal)&&url.Contains("domain=example.yikai")&&url.Contains("channel=stable")&&url.Contains("site_name=")&&url.Contains("php=8.2")&&url.Contains("&t="))
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK){Content=new StringContent("""{"code":0,"data":{"has_update":false,"latest_version":"1.19.9","upgrade_access":{"allowed":false}}}""")});
        if(url.StartsWith("https://api.wordpress.org/core/version-check/1.7/?",StringComparison.Ordinal)&&url.Contains("locale=en_US"))
            return Task.FromResult(new HttpResponseMessage(HttpStatusCode.OK){Content=new StringContent("""{"offers":[{"response":"upgrade","current":"6.8.3"}]}""")});
        throw new Exception("Unexpected update URL: "+url);
    }
}
