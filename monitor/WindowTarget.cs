using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;

partial class Host {
    const uint QueryLimitedInformation=0x1000;
    long creation;
    static readonly string[] Names={"MaaEnd","MXU","mxu-tauri"};
    [DllImport("kernel32.dll",SetLastError=true)]
    static extern IntPtr OpenProcess(uint access,bool inherit,int pid);
    [DllImport("kernel32.dll",SetLastError=true,CharSet=CharSet.Unicode)]
    static extern bool QueryFullProcessImageNameW(IntPtr process,uint flags,StringBuilder file,ref int size);
    [DllImport("kernel32.dll",SetLastError=true)]
    static extern bool GetProcessTimes(IntPtr proc,out long start,out long end,out long kernel,out long user);
    [DllImport("kernel32.dll")] static extern bool CloseHandle(IntPtr h);
    [DllImport("kernel32.dll")] static extern bool ProcessIdToSessionId(int pid,out int session);
    static Win32Exception Failed(string stage,int id){
        int code=Marshal.GetLastWin32Error();
        return new Win32Exception(code,stage+" PID="+id+" Win32="+code+" "+new Win32Exception(code).Message);
    }
    static long Created(IntPtr h,int id){
        long start,end,k,u;
        if(!GetProcessTimes(h,out start,out end,out k,out u))throw Failed("GetProcessTimes",id);
        return start;
    }
    // Do not use Process.MainModule, StartTime, or HasExited on an elevated process.
    internal static Host Identify(int id,int port){
        int sid;
        if(!ProcessIdToSessionId(id,out sid)||sid!=Process.GetCurrentProcess().SessionId)return null;
        IntPtr handle=OpenProcess(QueryLimitedInformation,false,id);
        if(handle==IntPtr.Zero)throw Failed("OpenProcess(QUERY_LIMITED_INFORMATION)",id);
        try{
            int size=32768;
            var buf=new StringBuilder(size);
            if(!QueryFullProcessImageNameW(handle,0,buf,ref size))throw Failed("QueryFullProcessImageNameW",id);
            string image=buf.ToString(),name=Path.GetFileName(image);
            if(!Names.Any(n=>String.Equals(name,n+".exe",StringComparison.OrdinalIgnoreCase)))return null;
            long start=Created(handle,id);
            return new Host{Port=port,Pid=id,Root=Path.GetDirectoryName(image),creation=start,
                Key="Local\\MaaReporter5-"+id+"-"+start+"-"+port+"-"};
        }finally{CloseHandle(handle);}
    }
    public bool Current(){
        IntPtr handle=OpenProcess(QueryLimitedInformation,false,Pid);
        if(handle==IntPtr.Zero){
            var failure=Failed("OpenProcess(verify)",Pid);
            if(failure.NativeErrorCode==87)return false;
            throw failure;
        }
        try{return Created(handle,Pid)==creation;}
        finally{CloseHandle(handle);}
    }
}