pub trait Sink{
    fn send(&mut self, span : Span);
    fn receive(&mut self, span : Span);
}