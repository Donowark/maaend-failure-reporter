using System;
using System.Diagnostics;
using System.Drawing;
using System.Drawing.Imaging;
using System.Runtime.InteropServices;
using System.Runtime.InteropServices.WindowsRuntime;
using System.Threading;
using Windows.Graphics.Capture;
using Windows.Graphics.DirectX;
using Windows.Graphics.DirectX.Direct3D11;
using Windows.Graphics.Imaging;
using Windows.Storage.Streams;

[ComImport, Guid("3628E81B-3CAC-4C60-B7F4-23CE0E0C3356"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface ICaptureInterop {
    void CreateForWindow(IntPtr hwnd, ref Guid iid, out IntPtr item);
}

sealed class WindowCamera : IDisposable {
    [DllImport("d3d11.dll")] static extern int D3D11CreateDevice(IntPtr adapter, int driver, IntPtr software, uint flags, IntPtr levels, uint n, uint sdk, out IntPtr device, out int level, out IntPtr context);
    [DllImport("d3d11.dll")] static extern int CreateDirect3D11DeviceFromDXGIDevice(IntPtr dxgi, out IntPtr device);
    [DllImport("user32.dll",SetLastError=true)] static extern bool PrintWindow(IntPtr hwnd, IntPtr dc, uint flags);
    [DllImport("user32.dll",SetLastError=true)] static extern bool GetWindowRect(IntPtr hwnd, out Rect r);
    [DllImport("user32.dll")] internal static extern bool IsIconic(IntPtr hwnd);
    [DllImport("user32.dll")] internal static extern bool IsWindowVisible(IntPtr hwnd);
    [DllImport("user32.dll")] internal static extern uint GetWindowThreadProcessId(IntPtr hwnd, out int pid);
    [DllImport("user32.dll")] internal static extern IntPtr SetThreadDpiAwarenessContext(IntPtr v);
    [StructLayout(LayoutKind.Sequential)] struct Rect {public int l,t,r,b;}
    IDirect3DDevice device;
    Direct3D11CaptureFramePool pool;
    GraphicsCaptureSession session;
    GraphicsCaptureItem item;
    int width,height;
    bool unsupported;
    readonly IntPtr hwnd;
    readonly int pid;
    public string Method,Error;
    string wgcFailure;
    public string WgcFailure {get{return wgcFailure;}}
    public WindowCamera(IntPtr window,int process){hwnd=window;pid=process;}
    bool Valid(){
        int owner;
        return hwnd!=IntPtr.Zero && GetWindowThreadProcessId(hwnd,out owner)!=0 && owner==pid && IsWindowVisible(hwnd) && !IsIconic(hwnd);
    }
    static IDirect3DDevice NewDevice(){
        IntPtr d=IntPtr.Zero,c=IntPtr.Zero,dxgi=IntPtr.Zero,wr=IntPtr.Zero;
        int lvl;
        try {
            Marshal.ThrowExceptionForHR(D3D11CreateDevice(IntPtr.Zero,1,IntPtr.Zero,32,IntPtr.Zero,0,7,out d,out lvl,out c));
            Guid id=new Guid("54EC77FA-1377-44E6-8C32-88FD5F44C84C");
            Marshal.ThrowExceptionForHR(Marshal.QueryInterface(d,ref id,out dxgi));
            Marshal.ThrowExceptionForHR(CreateDirect3D11DeviceFromDXGIDevice(dxgi,out wr));
            return (IDirect3DDevice)Marshal.GetObjectForIUnknown(wr);
        } finally {
            foreach(IntPtr q in new[]{wr,dxgi,c,d}) if(q!=IntPtr.Zero)Marshal.Release(q);
        }
    }
    static void Limits(int w,int h){
        if(w<160||h<100||(long)w*h>17000000)throw new InvalidOperationException("窗口尺寸不适合截图");
    }
    void Open(){
        if(!GraphicsCaptureSession.IsSupported())throw new NotSupportedException("WGC unavailable");
        var f=(ICaptureInterop)WindowsRuntimeMarshal.GetActivationFactory(typeof(GraphicsCaptureItem));
        Guid id=new Guid("79C3F95B-31F7-4EC2-A464-632EF5D30760");
        IntPtr ptr;
        f.CreateForWindow(hwnd,ref id,out ptr);
        try{item=(GraphicsCaptureItem)Marshal.GetObjectForIUnknown(ptr);}finally{Marshal.Release(ptr);}
        var size=item.Size;
        width=size.Width;height=size.Height;Limits(width,height);
        device=NewDevice();
        pool=Direct3D11CaptureFramePool.CreateFreeThreaded(device,DirectXPixelFormat.B8G8R8A8UIntNormalized,2,size);
        session=pool.CreateCaptureSession(item);
        session.IsCursorCaptureEnabled=false;
        session.StartCapture();
    }
    Bitmap Wgc(){
        if(pool==null)Open();
        var sw=Stopwatch.StartNew();
        while(sw.ElapsedMilliseconds<800){
            var next=pool.TryGetNextFrame();
            if(next!=null){
                // A background poller runs much slower than the compositor.
                // Discard queued frames in favor of the most recent one.
                for(int j=0;j<2;j++){
                    var newer=pool.TryGetNextFrame();
                    if(newer==null)break;
                    next.Dispose();next=newer;
                }
            }
            using(var frame=next){
                if(frame==null){Thread.Sleep(18);continue;}
                var s=frame.ContentSize;
                if(s.Width!=width||s.Height!=height){
                    Limits(s.Width,s.Height);width=s.Width;height=s.Height;
                    pool.Recreate(device,DirectXPixelFormat.B8G8R8A8UIntNormalized,2,s);continue;
                }
                var op=SoftwareBitmap.CreateCopyFromSurfaceAsync(frame.Surface);
                var info=(Windows.Foundation.IAsyncInfo)op;
                while(info.Status==Windows.Foundation.AsyncStatus.Started){
                    if(sw.ElapsedMilliseconds>1500){info.Cancel();throw new TimeoutException("GPU copy");}
                    Thread.Sleep(4);
                }
                using(var copy=op.GetResults()){
                    byte[] bytes=new byte[width*height*4];
                    var buffer=new Windows.Storage.Streams.Buffer((uint)bytes.Length);
                    copy.CopyToBuffer(buffer);
                    using(var reader=DataReader.FromBuffer(buffer))reader.ReadBytes(bytes);
                    var b=new Bitmap(width,height,PixelFormat.Format32bppRgb);
                    var d=b.LockBits(new Rectangle(0,0,width,height),ImageLockMode.WriteOnly,b.PixelFormat);
                    try{Marshal.Copy(bytes,0,d.Scan0,bytes.Length);}finally{b.UnlockBits(d);}
                    return b;
                }
            }
        }
        throw new TimeoutException("未收到窗口帧");
    }
    Bitmap Print(){
        Rect r;
        if(!GetWindowRect(hwnd,out r))throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error());
        int w=r.r-r.l,h=r.b-r.t;Limits(w,h);
        var b=new Bitmap(w,h,PixelFormat.Format32bppRgb);
        bool ok;int code;
        using(var g=Graphics.FromImage(b)){
            IntPtr dc=g.GetHdc();
            try{ok=PrintWindow(hwnd,dc,2);code=Marshal.GetLastWin32Error();}finally{g.ReleaseHdc(dc);}
        }
        if(ok)return b;b.Dispose();
        throw new InvalidOperationException("PrintWindow 返回 false，Win32="+code);
    }
    internal static bool HasContent(Bitmap b){
        if(b==null)return false;
        int min=765,max=0,n=0;
        for(int y=b.Height/6;y<b.Height*9/10;y+=Math.Max(1,b.Height/42))
        for(int x=b.Width/10;x<b.Width*9/10;x+=Math.Max(1,b.Width/58)){
            var px=b.GetPixel(x,y);int l=px.R+px.G+px.B;
            min=Math.Min(min,l);max=Math.Max(max,l);if(l>45)n++;
        }
        return max-min>46 && n>30;
    }
    public Bitmap Read(){
        SetThreadDpiAwarenessContext(new IntPtr(-4));
        Error=null;
        if(!Valid()){Error="窗口最小化、隐藏或进程不匹配";return null;}
        for(int i=unsupported?1:0;i<2;i++){
            Bitmap b=null;string detail="空白窗口或无有效图像";
            try{
                if(!Valid()){Error="捕获过程中主窗口不可用";return null;}
                b=i==0?Wgc():Print();
                if(Valid()&&HasContent(b)){Method=i==0?"WGC":"PrintWindow";if(i==0)wgcFailure=null;return b;}

            }catch(Exception e){detail=Program.Describe(e);
                if(i==0&&(e is UnauthorizedAccessException||e is NotSupportedException))unsupported=true;
#if TEST
                Console.WriteLine(e);
#endif
            }
            if(b!=null)b.Dispose();
            if(i==0){wgcFailure=detail;Dispose();}
            else Error="WGC: "+wgcFailure+" | PrintWindow: "+detail;
        }
        return null;
    }
    public void Dispose(){
        if(session!=null){session.Dispose();session=null;}
        if(pool!=null){pool.Dispose();pool=null;}
        if(device!=null){device.Dispose();device=null;}
        item=null;
    }
}