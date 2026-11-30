using YikaiLocal;

internal static class Render
{
    [STAThread]
    static void Main(string[] args)
    {
        var output=args[0];
        var root=Path.Combine(Path.GetTempPath(),"yikai-site-update-render-"+Guid.NewGuid().ToString("N"));
        try
        {
            var cms=Path.Combine(root,"wwwroot","cms.yikai");
            var wp=Path.Combine(root,"wwwroot","wordpress.yikai");
            Directory.CreateDirectory(Path.Combine(cms,"config"));
            Directory.CreateDirectory(Path.Combine(wp,"wp-admin"));Directory.CreateDirectory(Path.Combine(wp,"wp-includes"));
            File.WriteAllText(Path.Combine(cms,"config","version.php"),"<?php define('CMS_VERSION', '1.19.9');");
            File.WriteAllText(Path.Combine(wp,"wp-admin","index.php"),"<?php");
            File.WriteAllText(Path.Combine(wp,"wp-includes","version.php"),"<?php $wp_version = '6.8.0';");
            var settings=new Settings{Root=root,Sites=[
                new Site{Id="cms",Title="YikaiCMS",Domain="cms.yikai",Directory=cms,Template="yikaicms",Database="none"},
                new Site{Id="wp",Title="WordPress",Domain="wordpress.yikai",Directory=wp,Template="wordpress",Database="none"}
            ]};
            ApplicationConfiguration.Initialize();
            using var form=new MainForm(settings,new Runtime(settings),true,false);
            form.Show();Application.DoEvents();
            var folder=Path.GetDirectoryName(output);if(!string.IsNullOrEmpty(folder))Directory.CreateDirectory(folder);
            using var bitmap=new Bitmap(form.Width,form.Height);
            form.DrawToBitmap(bitmap,new Rectangle(Point.Empty,form.Size));bitmap.Save(output);
            var updateButton=form.Controls.Find("checkSiteUpdate",true).OfType<Button>().Single();
            if(!updateButton.Visible||!updateButton.Enabled||updateButton.Height<25)throw new Exception("Update button is not usable.");
            Console.WriteLine($"PASS YikaiCMS update button visible {updateButton.Width}x{updateButton.Height}");
            form.Controls.Find("projects",true).OfType<ListBox>().Single().SelectedIndex=1;Application.DoEvents();
            if(!updateButton.Visible||!updateButton.Enabled)throw new Exception("WordPress update button is not usable.");
            var wpImage=Path.Combine(folder??"",Path.GetFileNameWithoutExtension(output)+"-wordpress.png");
            using var wpBitmap=new Bitmap(form.Width,form.Height);
            form.DrawToBitmap(wpBitmap,new Rectangle(Point.Empty,form.Size));wpBitmap.Save(wpImage);
            Console.WriteLine("PASS WordPress update button visible");
            form.Close();
        }
        finally{if(Directory.Exists(root))Directory.Delete(root,true);}
    }
}
