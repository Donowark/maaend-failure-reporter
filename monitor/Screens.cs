using System;
using System.IO;
using System.Threading;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Imaging;
using System.Windows.Automation;

class Screens {
    readonly Host host;
    readonly Queue<Shot> recent=new Queue<Shot>();
    sealed class Shot {
        public Bitmap Image;
        public DateTime At;
    }
    readonly object gate=new object();
    volatile bool stop,debugPage;
    Bitmap version;
    public string Error="未获得有效的 MaaEnd 窗口帧";
    public Screens(Host h){host=h;}
    public static void Save(Bitmap b,string file){
        string temp=file+"."+Guid.NewGuid().ToString("N")+".tmp";
        try{b.Save(temp,ImageFormat.Png);File.Move(temp,file);}
        finally{if(File.Exists(temp))File.Delete(temp);}
    }
    // Observe the existing preparation step, without navigating or activating a window.
    void CheckDebug(){
        try{
            var until=DateTime.UtcNow.AddSeconds(28);
            while(!stop&&DateTime.UtcNow<until&&version==null){
                IntPtr h=host.Window();
                if(h!=IntPtr.Zero){
                    var w=AutomationElement.FromHandle(h);
                    var c=new PropertyCondition(AutomationElement.NameProperty,"保存调试图像");
                    var e=w.FindFirst(TreeScope.Descendants,c);
                    debugPage=e!=null&&!e.Current.IsOffscreen;
                }
                Thread.Sleep(220);
            }
        }catch(Exception e){Program.Note("调试页识别 "+e.Message);}
        finally{debugPage=false;}
    }
    public void Start(){
        new Thread(CheckDebug){IsBackground=true}.Start();
        new Thread(Loop){IsBackground=true}.Start();
    }
    public void Stop(){stop=true;lock(gate){
        while(recent.Count!=0)recent.Dequeue().Image.Dispose();
        if(version!=null){version.Dispose();version=null;}
    }}
    void Loop(){
        IntPtr previous=IntPtr.Zero;
        WindowCamera camera=null;
        try{
            while(!stop){
                IntPtr w=host.Window();
                if(w!=previous){
                    if(camera!=null)camera.Dispose();
                    previous=w;camera=w==IntPtr.Zero?null:new WindowCamera(w,host.Pid);
                }
                if(camera!=null){
                    bool debug=debugPage;
                    var b=camera.Read();
                    if(b!=null){
                        lock(gate){
                            if(stop){b.Dispose();return;}
                            if(debug&&debugPage&&version==null)version=(Bitmap)b.Clone();
                            recent.Enqueue(new Shot{At=DateTime.Now,Image=b});
                            while(recent.Count>3)recent.Dequeue().Image.Dispose();
                        }
                    }else Error=camera.Error;
                }
                Thread.Sleep(debugPage?250:850);
            }
        }catch(Exception e){Error=e.Message;Program.Note("窗口采集 "+Error);}
        finally{if(camera!=null)camera.Dispose();}
    }
    public void Dump(TaskRecord f,string folder,bool after){
        var frames=new List<Shot>();
        Bitmap v=null;
        string ver=Path.Combine(folder,"MaaEnd-debug.png");
        lock(gate){
            if(version!=null&&!File.Exists(ver))v=(Bitmap)version.Clone();
            foreach(var s in recent){
                double age=(s.At-f.Seen).TotalSeconds;
                if(age>=-3.6&&age<=4.5&&(after?age>0:age<=0))
                    frames.Add(new Shot{At=s.At,Image=(Bitmap)s.Image.Clone()});
            }
        }
        try{
            if(v!=null)Save(v,ver);
            foreach(var s in frames){
                string file=f.Prefix+"-MXU-"+s.At.ToString("HHmmss-fff")+".png";
                string dest=Path.Combine(folder,file);
                if(!File.Exists(dest))Save(s.Image,dest);
                if(f.Software==null||!after||!f.After){f.Software=file;f.After=after;}
            }
            if(f.Software==null)f.Missing=Error;
        }finally{
            if(v!=null)v.Dispose();
            foreach(var s in frames)s.Image.Dispose();
        }
    }
}