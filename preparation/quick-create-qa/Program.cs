using YikaiLocal;

static class Program
{
    static IEnumerable<Control> Desc(Control root)
    {
        foreach(Control child in root.Controls)
        {
            yield return child;
            foreach(var nested in Desc(child))yield return nested;
        }
    }
    static void Check(bool condition,string message)
    {
        Console.WriteLine((condition?"PASS ":"FAIL ")+message);
        if(!condition)Environment.ExitCode=1;
    }
    [STAThread]
    static void Main(string[] args)
    {
        var output=args.Length>0?Path.GetFullPath(args[0]):Path.Combine(Path.GetTempPath(),"yikai-quick-create-shots");
        Directory.CreateDirectory(output);
        var root=Path.Combine(Path.GetTempPath(),"yikai-quick-create-"+Guid.NewGuid().ToString("N"));
        Directory.CreateDirectory(Path.Combine(root,"soft","php","8.5"));
        File.WriteAllBytes(Path.Combine(root,"soft","php","8.5","php-cgi.exe"),[]);
        ApplicationConfiguration.Initialize();
        try
        {
            foreach(var language in new[]{"zh","en","ja"})
            {
                var settings=Settings.Load(root);settings.Language=language;settings.Save();
                using var form=new MainForm(settings,new Runtime(settings),true,false);
                form.Show();Application.DoEvents();
                var add=Desc(form).OfType<Button>().Single(button=>button.Name=="addProject");
                Check(add.Text==(language switch{"zh"=>"新建项目","en"=>"New project",_=>"新規プロジェクト"}),$"{language} direct-create button text");
                foreach(var wordpress in new[]{false,true})
                {
                    bool done=false;
                    using var timer=new System.Windows.Forms.Timer{Interval=120};
                    timer.Tick+=(_,_)=>{
                        var dialog=Application.OpenForms.Cast<Form>().FirstOrDefault(window=>window.Name=="projectEditor"&&window.Owner==form);
                        if(dialog==null)return;
                        timer.Stop();
                        var quick=Desc(dialog).Single(control=>control.Name=="quickCreateProject");
                        var name=Desc(dialog).OfType<TextBox>().Single(control=>control.Name=="quickProjectName");
                        var choice=Desc(dialog).OfType<Choice>().Single(control=>control.Name=="quickProjectKind");
                        var confirm=Desc(dialog).OfType<Button>().Single(control=>control.Name=="confirmQuickProject");
                        var more=Desc(dialog).OfType<Button>().Single(control=>control.Name=="moreProjectSettings");
                        Check(quick.Visible&&choice.Items.Count==2&&!confirm.Enabled,$"{language} quick dialog has two choices and waits for a name");
                        Check(name.PlaceholderText.Contains(language=="zh"?"英文":language=="en"?"letters":"英数字"),$"{language} English-or-number name hint");
                        name.Text=wordpress?"wp.demo":"demo1";choice.SelectedIndex=wordpress?1:0;Application.DoEvents();
                        Check(confirm.Enabled&&Desc(dialog).OfType<Label>().Single(label=>label.Name=="quickProjectHint").Text.Contains((wordpress?"wp-demo":"demo1")+".localhost"),$"{language} generated localhost preview");
                        var quickSize=dialog.ClientSize;
                        if(!wordpress)
                        {
                            using var image=new Bitmap(dialog.Width,dialog.Height);
                            dialog.DrawToBitmap(image,new Rectangle(Point.Empty,dialog.Size));
                            image.Save(Path.Combine(output,$"quick-{language}.png"));
                        }
                        more.PerformClick();Application.DoEvents();
                        Check(dialog.ClientSize.Width>quickSize.Width&&dialog.ClientSize.Height>quickSize.Height,$"{language} advanced dialog expands in both directions");
                        if(!wordpress)
                        {
                            Console.WriteLine($"{language} advanced client={dialog.ClientSize.Width}x{dialog.ClientSize.Height} workarea={Screen.FromControl(dialog).WorkingArea.Width}x{Screen.FromControl(dialog).WorkingArea.Height}");
                            using var advancedImage=new Bitmap(dialog.Width,dialog.Height);
                            dialog.DrawToBitmap(advancedImage,new Rectangle(Point.Empty,dialog.Size));
                            advancedImage.Save(Path.Combine(output,$"advanced-{language}.png"));
                        }
                        var kind=Desc(dialog).OfType<Choice>().Single(control=>control.Name=="projectKind");
                        var php=Desc(dialog).OfType<Choice>().Single(control=>control.Name=="projectPhp");
                        var database=Desc(dialog).OfType<Choice>().Single(control=>control.Name=="projectDatabase");
                        var databaseName=Desc(dialog).OfType<TextBox>().Single(control=>control.Name=="projectDatabaseName");
                        var databaseUser=Desc(dialog).OfType<TextBox>().Single(control=>control.Name=="projectDatabaseUser");
                        var domain=Desc(dialog).OfType<TextBox>().Single(control=>control.Name=="projectDomain");
                        var save=Desc(dialog).OfType<Button>().Single(control=>control.Name=="saveProject");
                        Check(!quick.Visible&&kind.SelectedIndex==(wordpress?2:1)&&php.Text=="8.5"&&database.SelectedIndex==0,$"{language} advanced defaults for {(wordpress?"WordPress":"YikaiCMS")}");
                        Check(domain.Text==(wordpress?"wp-demo":"demo1")+".localhost",$"{language} domain carried into details");
                        Check(databaseName.Text==(wordpress?"wp_demo":"demo1"),$"{language} database name follows project name");
                        Check(databaseUser.Text==databaseName.Text,$"{language} database user matches name");
                        var saveBounds=dialog.RectangleToClient(save.RectangleToScreen(save.ClientRectangle));
                        Check(saveBounds.Bottom<=dialog.ClientSize.Height&&saveBounds.Right<=dialog.ClientSize.Width,$"{language} advanced footer is visible");
                        dialog.DialogResult=DialogResult.Cancel;dialog.Close();done=true;
                    };
                    timer.Start();add.PerformClick();
                    Check(done,$"{language} dialog opened directly");
                }
                form.Close();
            }
        }
        finally
        {
            var temp=Path.GetFullPath(Path.GetTempPath()).TrimEnd(Path.DirectorySeparatorChar)+Path.DirectorySeparatorChar;
            if(root.StartsWith(temp,StringComparison.OrdinalIgnoreCase))Directory.Delete(root,true);
        }
    }
}
